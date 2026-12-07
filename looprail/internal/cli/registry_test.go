package cli

import (
	"flag"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
)

// TestHiddenNodesAgreeAcrossHelpForms checks that help --json names every
// hidden node as help does, with its own entry, though the listing leaves
// it out.
func TestHiddenNodesAgreeAcrossHelpForms(t *testing.T) {
	listed := commandNames()
	hidden := 0
	for _, n := range allNodes() {
		if !n.hidden {
			continue
		}
		hidden++
		words := strings.Fields(n.path)
		if code, _, errOut := runCLI(t, append([]string{"help"}, words...)...); code != 0 || errOut != "" {
			t.Errorf("help %s: exit %d, stderr %q", n.path, code, errOut)
		}
		doc := helpJSONDoc(t, append([]string{"--json"}, words...)...)
		if len(doc.Commands) != 1 || doc.Commands[0].Name != n.path || doc.Commands[0].Summary != n.summary {
			t.Errorf("help --json %s: %+v", n.path, doc.Commands)
		}
		if slices.Contains(listed, n.path) {
			t.Errorf("help --json lists the hidden %s", n.path)
		}
	}
	if hidden == 0 {
		t.Error("no hidden node to check")
	}
}

// nodeProblems is what n lacks of what every node declares: a summary,
// details, an example that calls it, exit codes, a completion kind for
// each argument and a value kind for each non-bool flag, and flag rules
// that name its own flags.
func nodeProblems(n *node) []string {
	var out []string
	add := func(format string, a ...any) { out = append(out, n.path+": "+fmt.Sprintf(format, a...)) }
	if n.summary == "" {
		add("no summary")
	}
	if len(n.details) == 0 {
		add("no details")
	}
	if !strings.HasPrefix(n.example+" ", "looprail "+n.path+" ") {
		add("the example %q does not call it", n.example)
	}
	if len(n.exits) == 0 {
		add("no exit codes")
	}
	if n.up == nil && !n.hidden && (!slices.Contains(groups, n.group) || n.position <= 0) {
		add("group %q and position %d, not a group of %v and a position above 0", n.group, n.position, groups)
	}
	for _, a := range n.arguments {
		if !slices.Contains(completeKinds, a.complete) {
			add("argument %s completes as %q, not one of %v", a.name, a.complete, completeKinds)
		}
		if (a.complete == completeChoices) != (len(a.choices) > 0) {
			add("argument %s completes as %q with the choices %v", a.name, a.complete, a.choices)
		}
	}
	fs := n.flagSet()
	has := func(name string) bool { return fs.Lookup(name) != nil }
	fs.VisitAll(func(f *flag.Flag) {
		if typ, _ := flagValue(f); typ == "bool" {
			return
		}
		v, ok := n.values[f.Name]
		switch {
		case !ok:
			add("--%s takes a value and has no value kind", f.Name)
		case !slices.Contains(completeKinds, v.complete):
			add("--%s completes as %q, not one of %v", f.Name, v.complete, completeKinds)
		case (v.complete == completeChoices) != (len(v.choices) > 0):
			add("--%s completes as %q with the choices %v", f.Name, v.complete, v.choices)
		}
	})
	named := slices.Concat(slices.Concat(n.conflicts...), n.deprecated, slices.Collect(maps.Keys(n.requires)), slices.Collect(maps.Keys(n.values)))
	for _, r := range n.requires {
		named = append(named, r...)
	}
	for _, f := range named {
		if !has(f) {
			add("names --%s, which it does not register", f)
		}
	}
	if (n.output != nil) != has("json") {
		add("a --json output schema is %v, a --json flag %v", n.output != nil, has("json"))
	}
	return out
}

// TestEveryNodeIsComplete checks every node of the tree, hidden ones
// included, for what it declares.
func TestEveryNodeIsComplete(t *testing.T) {
	for _, n := range allNodes() {
		for _, p := range nodeProblems(n) {
			t.Error(p)
		}
	}
	type place struct {
		parent, group string
		position      int
	}
	seen := map[place]string{}
	for _, n := range allNodes() {
		if n.hidden {
			continue
		}
		p := place{n.parent, n.groupName(), n.position}
		if other, ok := seen[p]; ok {
			t.Errorf("%s and %s share the position %d in %s", n.path, other, n.position, n.groupName())
		}
		seen[p] = n.path
	}
}

// A node a new file declares with no summary fails the completeness check.
func TestANodeWithNoSummaryIsIncomplete(t *testing.T) {
	n := &node{name: "made-up", path: "made-up", group: "Setup", position: 1, details: []string{"x"}, example: "looprail made-up", exits: exitsDone}
	if got := nodeProblems(n); !slices.Equal(got, []string{"made-up: no summary"}) {
		t.Errorf("problems %q", got)
	}
}

// TestDispatchAcceptsOnlyNodes checks that the words dispatch takes are the
// tree's: every node's path calls that node, and a word that is no
// top-level node is no command.
func TestDispatchAcceptsOnlyNodes(t *testing.T) {
	for _, n := range allNodes() {
		words := strings.Fields(n.path)
		got, depth, typed := lookup(append(slices.Clone(words), "x"))
		if got != n || depth != len(words) || typed != nil {
			t.Errorf("%s calls %v at depth %d", n.path, got, depth)
		}
	}
	var roots []string
	for _, n := range built() {
		roots = append(roots, n.name)
	}
	for _, w := range completions(processEnviron(), nil).values() {
		if !slices.Contains(roots, w) {
			t.Errorf("completion offers %s, which is no top-level node", w)
		}
	}
	for _, word := range []string{"nope", "resume", "post-tool-use", "-x", ""} {
		if slices.Contains(roots, word) {
			continue
		}
		code, out, errOut := runCLI(t, word)
		if code != 2 || out != "" || !strings.Contains(errOut, fmt.Sprintf("%q is not a command", word)) {
			t.Errorf("%q: exit %d, stdout %q, stderr %q", word, code, out, errOut)
		}
	}
}

// TestEveryNodeHelpBehaves runs every node with --help, which prints what
// help prints for it, on stdout with no escape codes, and with a flag it
// does not have, which exits 2 and says why on stderr.
func TestEveryNodeHelpBehaves(t *testing.T) {
	for _, n := range allNodes() {
		words := strings.Fields(n.path)
		code, help, errOut := runCLI(t, append([]string{"help"}, words...)...)
		if code != 0 || errOut != "" || !strings.HasPrefix(strings.SplitN(help, "\n", 2)[0]+" ", "looprail "+n.path+" ") {
			t.Errorf("help %s: exit %d, stdout %q, stderr %q", n.path, code, help, errOut)
		}
		if strings.Contains(help, "\x1b") {
			t.Errorf("help %s writes escape codes to a buffer: %q", n.path, help)
		}
		if n.rawArgs {
			// The completion protocol completes --help as any other word.
			continue
		}
		for _, h := range []string{"--help", "-h"} {
			code, out, errOut := runCLI(t, append(slices.Clone(words), h)...)
			if code != 0 || errOut != "" || out != help {
				t.Errorf("%s %s: exit %d, stderr %q, stdout\n%s\nwant\n%s", n.path, h, code, errOut, out, help)
			}
		}
		code, out, errOut := runCLI(t, append(slices.Clone(words), "--no-such-flag")...)
		if code != 2 || out != "" || errOut == "" {
			t.Errorf("%s --no-such-flag: exit %d, stdout %q, stderr %q", n.path, code, out, errOut)
		}
		if n.run != nil && n.hasFlags() && !strings.Contains(errOut, "flag provided but not defined: -no-such-flag\nRun looprail help "+n.path+" for its flags.\n") {
			t.Errorf("%s --no-such-flag: stderr %q", n.path, errOut)
		}
	}
}
