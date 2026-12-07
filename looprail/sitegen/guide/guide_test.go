package guide

import (
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/cli"
)

// loaded are the sources of this checkout, whose root is three folders above
// the package.
var loaded = sync.OnceValues(func() (sources, error) {
	return load(filepath.Join("..", "..", ".."))
})

// checkoutSources are the checkout's sources, with guides and cmds copied so
// a test may change them.
func checkoutSources(t *testing.T) sources {
	t.Helper()
	s, err := loaded()
	if err != nil {
		t.Fatal(err)
	}
	s.guides = maps.Clone(s.guides)
	s.cmds = slices.Clone(s.cmds)
	return s
}

// pageFails builds the page of s and fails the test unless the build fails
// with each of wants.
func pageFails(t *testing.T, s sources, wants ...string) {
	t.Helper()
	_, err := page(s)
	if err == nil {
		t.Fatalf("the page builds, want an error with %q", wants)
	}
	for _, want := range wants {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the error does not hold %q:\n%v", want, err)
		}
	}
}

func TestTheCheckoutsPageBuilds(t *testing.T) {
	t.Parallel()
	body, err := page(checkoutSources(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`<nav id="toc"`, `<input id="q"`, `<nav class="pager"`, `<section id="telemetry" data-title="Telemetry">`} {
		if !strings.Contains(body, want) {
			t.Errorf("the page lacks %s", want)
		}
	}
}

// Every command help --json lists has a section, which the index links to,
// with a row for each of its arguments, flags and exit codes, its usage and
// its example.
func TestEachCommandHasASectionWithItsFlagsAndExitCodes(t *testing.T) {
	t.Parallel()
	s := checkoutSources(t)
	body, err := page(s)
	if err != nil {
		t.Fatal(err)
	}
	_, index, _ := strings.Cut(body, `<section id="cli"`)
	index, _, _ = strings.Cut(index, "</section>")
	for _, c := range s.cmds {
		id := commandID(c.Name)
		_, section, ok := strings.Cut(body, `<section id="`+id+`"`)
		if !ok {
			t.Errorf("%s has no section #%s", c.Name, id)
			continue
		}
		section, _, _ = strings.Cut(section, "</section>")
		if !strings.Contains(index, `href="#`+id+`"`) {
			t.Errorf("the index does not link to #%s", id)
		}
		if err := checkCommand(c, section); err != nil {
			t.Error(err)
		}
		for _, w := range []string{c.Usage, c.Example} {
			if !strings.Contains(section, esc(w)) {
				t.Errorf("the section of %s does not hold %q", c.Name, w)
			}
		}
	}
}

// A section that lacks a row for a flag or an exit code of its node, or has
// a row for one its node lacks, fails the check, naming each.
func TestASectionThatDiffersFromItsNodeFails(t *testing.T) {
	t.Parallel()
	s := checkoutSources(t)
	i := slices.IndexFunc(s.cmds, func(c cli.CommandDoc) bool { return c.Name == "runs resume" })
	c := s.cmds[i]
	text, err := commandMarkdown(c)
	if err != nil {
		t.Fatal(err)
	}
	section, _ := md{}.html(text)
	if err := checkCommand(c, section); err != nil {
		t.Fatal(err)
	}
	more := c
	more.Flags = append(slices.Clone(c.Flags), cli.FlagDoc{Name: "--made-up"})
	more.ExitCodes = append(slices.Clone(c.ExitCodes), cli.ExitDoc{Code: 42})
	err = checkCommand(more, section)
	for _, want := range []string{"runs resume", "no row for the flag --made-up", "no row for the exit code 42"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("got %v, want an error with %q", err, want)
		}
	}
	fewer := c
	fewer.Flags, fewer.ExitCodes = c.Flags[1:], c.ExitCodes[1:]
	err = checkCommand(fewer, section)
	for _, want := range []string{"a row for the flag " + c.Flags[0].Name, "a row for the exit code"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("got %v, want an error with %q", err, want)
		}
	}
}

// A command with no page to see also fails the build, naming it.
func TestACommandWithNoSeeAlsoFails(t *testing.T) {
	t.Parallel()
	s := checkoutSources(t)
	s.cmds = append(s.cmds, cli.CommandDoc{Name: "made up", Group: "Setup", Summary: "Do nothing", Usage: "looprail made up"})
	pageFails(t, s, "the command made up has no pages to see also")
}

func TestHelpTextIsMarkdown(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"writes operator/answers/<n>.md":   `writes operator/answers/\<n>.md`,
		"--web and --tui pick (--std too)": "`--web` and `--tui` pick (`--std` too)",
		"a run-id, not a --":               "a run-id, not a --",
	} {
		if got := helpText(in); got != want {
			t.Errorf("helpText(%q) = %q, want %q", in, got, want)
		}
	}
}

// A section of a guide that is in no group of the contents fails the build,
// naming it.
func TestASectionInNoGroupFails(t *testing.T) {
	t.Parallel()
	s := checkoutSources(t)
	s.guides["running.md"] += "\n## A made-up section\n\nIt is in no group.\n"
	pageFails(t, s, `the guides' section "A made-up section", #a-made-up-section, is in no group of the contents`)
}

// A page of site/mds/ on neither the spec page nor the docs page fails the
// build, naming it.
func TestAGuideOnNeitherPageFails(t *testing.T) {
	t.Parallel()
	s := checkoutSources(t)
	s.guides["made-up.md"] = "# Made up\n\nText.\n"
	pageFails(t, s, "site/mds/made-up.md is on neither the spec page nor the docs page")
}

// A link from a guide to a Markdown file of the sources the page does not
// hold, a relative link or picture that leads to no file, and an in-page
// link to no anchor, fail the build with the file and the link. A link to a
// doc the site does not serve, which is there, is drawn as text.
func TestADeadLinkFails(t *testing.T) {
	t.Parallel()
	s := checkoutSources(t)
	s.guides["operator.md"] += "\nSee [gone](gone.md), [the rules](../../docs/LRPS/rules/gone.md), [nowhere](#nowhere), [a contributor's doc](../../docs/contributing/checks.md) and [a gone one](../../docs/contributing/gone.md).\n\n<img src=\"../../assets/diagrams/gone.svg\" alt=\"Gone\">\n"
	s.guides["glossary.md"] += "\nSee [a heading that is not there](running.md#not-a-heading).\n"
	_, err := page(s)
	if err == nil {
		t.Fatal("the page builds with dead links")
	}
	for _, want := range []string{
		"site/mds/operator.md: gone.md: the page holds no such Markdown file",
		"site/mds/operator.md: ../../docs/LRPS/rules/gone.md: the page holds no such Markdown file",
		"site/mds/operator.md: ../../docs/contributing/gone.md: leads to no file",
		"site/mds/operator.md: ../../assets/diagrams/gone.svg: leads to no file",
		"site/mds/operator.md: #nowhere: the page has no anchor #nowhere",
		"site/mds/glossary.md: running.md#not-a-heading: the page has no anchor #not-a-heading",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the error does not hold %q:\n%v", want, err)
		}
	}
	if strings.Contains(err.Error(), "checks.md") {
		t.Errorf("a link to a doc the site does not serve fails the build:\n%v", err)
	}
}

// Links between the sources become anchors, a link to a guide of the docs
// page goes there, and one to a recipe of the docs page stays as written.
func TestLinksBecomeAnchors(t *testing.T) {
	t.Parallel()
	s := checkoutSources(t)
	m := md{source: "site/mds/x.md", dir: "site/mds", files: files(s), links: &links{}, root: s.root}
	got, _ := m.html("[a](run-folder.md#checkpoints) [b](../../docs/reference/mcp/start_looprail.md) [c](../../docs/LRPS/README.md) " +
		"[d](quickstart.md#before-you-start) [e](install.md) [f](../../docs/reference/cli/runs-resume.md#flags) [g](../../docs/contributing/checks.md) [h](../docs/#harness)")
	for _, want := range []string{
		`<a href="#checkpoints">a</a>`,
		`<a href="#tool-start_looprail">b</a>`,
		`<a href="#format">c</a>`,
		`<a href="../docs/">d</a>`,
		`<a href="../docs/">e</a>`,
		`<a href="#command-runs-resume-flags">f</a>`,
		` g`,
		`<a href="../docs/#harness">h</a>`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the links render as\n%s\nwant %s", got, want)
		}
	}
	if len(m.links.dead) > 0 {
		t.Errorf("dead links: %q", m.links.dead)
	}
}

// The page shows goose where the history names pi.
func TestTheHistoryShowsGooseForPi(t *testing.T) {
	t.Parallel()
	if got, want := pi.ReplaceAllString("pi-acp and pi, or `pi`, not api, pip or pine", "goose"), "goose and goose, or `goose`, not api, pip or pine"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	s := checkoutSources(t)
	if !pi.MatchString(s.format) {
		t.Skip("the spec names pi nowhere")
	}
	body, err := page(s)
	if err != nil {
		t.Fatal(err)
	}
	if m := pi.FindString(body); m != "" {
		t.Errorf("the page names %s", m)
	}
}
