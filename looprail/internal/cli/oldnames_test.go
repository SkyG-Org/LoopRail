package cli

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// oldNameFiles are the files and folders that may name a renamed command by
// its old name: this test, whose allow-lists quote them, the pi extension,
// where the answer command is pi's own slash command, and the LRPs, which
// keep the names of their time.
var oldNameFiles = []string{
	"looprail/internal/cli/oldnames_test.go",
	"looprail/internal/install/pi/index.ts",
	"looprail/lrp/",
}

// oldNameLines are the lines that may: the guide's table of the old names.
var oldNameLines = []string{
	"site/mds/configuration.md:| `looprail status [--dir <run>]` | `looprail runs status <run>` | 2027-06-04 |",
	"site/mds/configuration.md:| `looprail answer` | `looprail runs answer` | 2027-06-04 |",
	"site/mds/configuration.md:| `looprail ask` | `looprail runs ask` | 2027-03-06 |",
	"site/mds/configuration.md:| `looprail reflect` | `looprail runs reflect` | 2027-03-06 |",
}

// TestNoTrackedFileNamesARenamedCommandByItsOldName keeps the old names of
// the commands that moved under runs out of the docs, the site and the code.
// The pattern is built from parts so this file passes. A hyphen after the
// word is another command, such as the hidden ask-tools.
func TestNoTrackedFileNamesARenamedCommandByItsOldName(t *testing.T) {
	root := filepath.Join("..", "..", "..")
	args := []string{"-C", root, "grep"}
	// A staged check runs in a copy of the tree with no .git, where every file
	// is one that would be tracked.
	if _, err := os.Stat(filepath.Join(root, ".git")); err != nil {
		args = append(args, "--no-index", "--exclude-standard")
	}
	pattern := "looprail" + " (ask|reflect|status|answer)" + "([^-[:alnum:]_]|$)"
	out, err := exec.Command("git", append(args, "-I", "-E", pattern)...).CombinedOutput()
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 && len(out) == 0 {
		return
	}
	if err != nil {
		t.Fatalf("git grep: %v\n%s", err, out)
	}
	var found []string
	for line := range strings.Lines(string(out)) {
		line = strings.TrimSuffix(line, "\n")
		if !allowedOldName(line) {
			found = append(found, line)
		}
	}
	if len(found) > 0 {
		t.Errorf("these lines name a command by its old name; use runs ask, runs reflect, runs status or runs answer:\n%s", strings.Join(found, "\n"))
	}
}

// allowedOldName says whether line, a path:text line of git grep, is one the
// allow-lists keep.
func allowedOldName(line string) bool {
	for _, f := range oldNameFiles {
		if !strings.HasSuffix(f, "/") {
			f += ":"
		}
		if strings.HasPrefix(line, f) {
			return true
		}
	}
	for _, l := range oldNameLines {
		if line == l {
			return true
		}
	}
	return false
}

// TestOldNamesGuideGivesTheCLIsDates holds the guide's table of the old
// names to the CLI, which hints at each with the date it works until: a
// command's row gives that date, or "no date" for none, and the table lists
// every old command the CLI still takes. An old flag has no date in the
// CLI, so its row gives none.
func TestOldNamesGuideGivesTheCLIsDates(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "site", "mds", "configuration.md"))
	if err != nil {
		t.Fatal(err)
	}
	_, table, ok := strings.Cut(string(data), "### Old names\n")
	if !ok {
		t.Fatal("configuration.md has no Old names section")
	}
	table, _, _ = strings.Cut(table, "\n#")
	until := map[string]string{}
	for _, n := range allNodes() {
		for _, a := range n.aliases {
			if !a.removed {
				until[a.path] = a.until
			}
		}
		if n.replacedBy != "" {
			until[n.path] = n.until
		}
	}
	dateText := func(d string) string {
		if d == "" {
			return "no date"
		}
		return d
	}
	listed := map[string]bool{}
	for line := range strings.Lines(table) {
		cells := strings.Split(strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(line), "| "), " |"), " | ")
		if !strings.HasPrefix(line, "| `") || len(cells) != 3 {
			continue
		}
		old, _, _ := strings.Cut(strings.TrimPrefix(cells[0], "`"), "`")
		old = strings.TrimPrefix(strings.ReplaceAll(old, `\|`, "|"), "looprail ")
		if strings.HasPrefix(old, "--") {
			if cells[2] != "no date" {
				t.Errorf("the guide gives the old flag %s the date %s, which the CLI does not have", old, cells[2])
			}
			continue
		}
		for _, path := range oldPaths(old) {
			at := path
			for at != "" {
				if _, ok := until[at]; ok {
					break
				}
				at = at[:max(strings.LastIndexByte(at, ' '), 0)]
			}
			switch {
			case at == "":
				t.Errorf("the guide lists %s, which the CLI does not take as an old name", path)
				continue
			case listed[at]:
			case dateText(until[at]) != cells[2]:
				t.Errorf("the guide says %s works until %s, and the CLI until %s", at, cells[2], dateText(until[at]))
			}
			listed[at] = true
		}
	}
	for path := range until {
		if !listed[path] {
			t.Errorf("the CLI takes the old name %s, which the guide's table of the old names does not list", path)
		}
	}
}

// oldPaths are the command paths a row of the guide's table of the old
// names spells: its words up to the first argument, with each a|b word as
// a and as b.
func oldPaths(old string) []string {
	paths := []string{""}
	for _, w := range strings.Fields(old) {
		if strings.HasPrefix(w, "[") || strings.HasPrefix(w, "<") {
			break
		}
		var next []string
		for _, p := range paths {
			for _, alt := range strings.Split(w, "|") {
				next = append(next, strings.TrimSpace(p+" "+alt))
			}
		}
		paths = next
	}
	return paths
}
