package guidedoc

import (
	"bytes"
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/cli"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/mcpserver"
)

func helpCommands(t *testing.T) []cli.CommandDoc {
	t.Helper()
	doc, err := cli.HelpDocument(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return doc.Commands
}

func commandReference(t *testing.T, cmds []cli.CommandDoc) map[string][]byte {
	t.Helper()
	proto, err := events.Protocol()
	if err != nil {
		t.Fatal(err)
	}
	tools, err := mcpserver.Catalog()
	if err != nil {
		t.Fatal(err)
	}
	pages, err := referencePages(tools, mcpserver.States(), proto, cmds)
	if err != nil {
		t.Fatal(err)
	}
	return pages
}

// Every command help --json lists has a page, which the index links to, and
// the page has a row for each of its arguments, flags and exit codes.
func TestEachCommandHasAPageWithItsFlagsAndExitCodes(t *testing.T) {
	cmds := helpCommands(t)
	pages := commandReference(t, cmds)
	index := string(pages[filepath.Join(ReferenceDir, "cli/README.md")])
	for _, c := range cmds {
		path := filepath.Join(ReferenceDir, commandPath(c.Name))
		page, ok := pages[path]
		if !ok {
			t.Errorf("%s has no page %s", c.Name, path)
			continue
		}
		if !strings.Contains(index, "]("+commandSlug(c.Name)+".md)") {
			t.Errorf("the index does not link to %s", path)
		}
		var want []string
		for _, a := range c.Arguments {
			want = append(want, "| `"+a.Name)
		}
		for _, f := range c.Flags {
			want = append(want, "| `"+f.Name+"` |")
		}
		for _, e := range c.ExitCodes {
			want = append(want, fmt.Sprintf("| %d | ", e.Code))
		}
		for _, w := range append(want, c.Usage, c.Example) {
			if !bytes.Contains(page, []byte(w)) {
				t.Errorf("%s does not hold %q", path, w)
			}
		}
	}
}

// A made-up flag and exit code of one command change that command's page
// and no other, and keep it within the limits.
func TestANewFlagOrExitCodeChangesOnlyItsCommandsPage(t *testing.T) {
	cmds := helpCommands(t)
	before := commandReference(t, cmds)
	// A flag's usage gets a full stop on the page, so it is one short of its
	// budget.
	what := strings.Repeat("a made-up text of the longest a description may be. ", 6)[:299]
	changed := slices.Clone(cmds)
	i := slices.IndexFunc(changed, func(c cli.CommandDoc) bool { return c.Name == "runs resume" })
	c := changed[i]
	c.Flags = append(slices.Clone(c.Flags), cli.FlagDoc{Name: "--made-up", Value: "string", ValueCount: 1, ValueNames: []string{"value"},
		Description: what, Repeatable: true, ConflictsWith: []string{"--web", "--tui"}, Requires: []string{"--force"}})
	c.ExitCodes = append(slices.Clone(c.ExitCodes), cli.ExitDoc{Code: 3, Meaning: what})
	changed[i] = c
	after := commandReference(t, changed)
	page := filepath.Join(ReferenceDir, "cli/runs-resume.md")
	for _, w := range []string{"| `--made-up` | `value` |", "| 3 | a made-up"} {
		if !bytes.Contains(after[page], []byte(w)) {
			t.Errorf("%s does not hold %q", page, w)
		}
	}
	for path, text := range before {
		if path != page && !bytes.Equal(text, after[path]) {
			t.Errorf("%s changed", path)
		}
	}
	if bytes.Equal(before[page], after[page]) {
		t.Errorf("%s did not change", page)
	}
}

// A command with no page to see also fails the generation, naming it.
func TestACommandWithNoSeeAlsoFails(t *testing.T) {
	cmds := append(helpCommands(t), cli.CommandDoc{Name: "made up", Group: "Setup", Summary: "Do nothing", Usage: "looprail made up"})
	proto, err := events.Protocol()
	if err != nil {
		t.Fatal(err)
	}
	tools, err := mcpserver.Catalog()
	if err != nil {
		t.Fatal(err)
	}
	_, err = referencePages(tools, mcpserver.States(), proto, cmds)
	if err == nil || !strings.Contains(err.Error(), "made up") {
		t.Errorf("got %v, want an error naming made up", err)
	}
}

func TestHelpTextIsMarkdown(t *testing.T) {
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
