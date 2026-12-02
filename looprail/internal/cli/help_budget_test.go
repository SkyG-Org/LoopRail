package cli

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
)

// A reference page is generated from help --json, one row of a table per
// string, so each string has a budget.
const (
	helpSummaryBudget = 160
	helpDetailsBudget = 6
	helpDetailBudget  = 200
	helpTextBudget    = 300
)

// helpOverBudget is what breaks a budget in commands, each naming the
// command and the string.
func helpOverBudget(commands []CommandDoc) []string {
	var out []string
	over := func(c CommandDoc, what, s string, budget int) {
		if n := len(s); n > budget {
			out = append(out, fmt.Sprintf("%s: %s has %d characters, more than %d: %q", c.Name, what, n, budget, s))
		}
	}
	for _, c := range commands {
		over(c, "summary", c.Summary, helpSummaryBudget)
		if n := len(c.Details); n > helpDetailsBudget {
			out = append(out, fmt.Sprintf("%s: %d details, more than %d", c.Name, n, helpDetailsBudget))
		}
		for i, d := range c.Details {
			over(c, fmt.Sprintf("detail %d", i+1), d, helpDetailBudget)
		}
		for _, a := range c.Arguments {
			over(c, "argument "+a.Name, a.Description, helpTextBudget)
		}
		for _, f := range c.Flags {
			over(c, "flag "+f.Name, f.Description, helpTextBudget)
		}
		for _, e := range c.ExitCodes {
			over(c, fmt.Sprintf("exit %d", e.Code), e.Meaning, helpTextBudget)
		}
	}
	return out
}

func TestHelpStringsKeepTheirBudget(t *testing.T) {
	doc, err := HelpDocument(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, msg := range helpOverBudget(doc.Commands) {
		t.Error(msg)
	}
	for _, c := range doc.Commands {
		if len(c.Details) == 0 {
			t.Errorf("%s has no details", c.Name)
		}
		if want := strings.Join(c.Details, " "); c.Description != want {
			t.Errorf("%s: description %q is not its details", c.Name, c.Description)
		}
	}
}

func TestHelpOverBudgetNamesTheCommandAndTheString(t *testing.T) {
	long := func(n int) string { return strings.Repeat("x", n+1) }
	commands := []CommandDoc{{
		Name:      "some command",
		Summary:   long(helpSummaryBudget),
		Details:   []string{"a", "b", "c", "d", "e", "f", long(helpDetailBudget)},
		Arguments: []ArgumentDoc{{Name: "run", Description: long(helpTextBudget)}},
		Flags:     []FlagDoc{{Name: "--web", Description: long(helpTextBudget)}},
		ExitCodes: []ExitDoc{{Code: 2, Meaning: long(helpTextBudget)}},
	}}
	got := strings.Join(helpOverBudget(commands), "\n")
	for _, want := range []string{
		"some command: summary has 161 characters",
		"some command: 7 details",
		"some command: detail 7 has 201 characters",
		"some command: argument run has 301 characters",
		"some command: flag --web has 301 characters",
		"some command: exit 2 has 301 characters",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	fits := []CommandDoc{{Name: "fits", Summary: long(helpSummaryBudget - 1), Details: []string{long(helpDetailBudget - 1)}}}
	if got := helpOverBudget(fits); len(got) != 0 {
		t.Errorf("strings at the budget: %q", got)
	}
}

// shellWords splits an example as a POSIX shell does a line of words with
// single and double quotes and no expansions.
func shellWords(line string) ([]string, error) {
	var words []string
	var word strings.Builder
	inWord := false
	var quote rune
	for _, r := range line {
		switch {
		case quote != 0 && r == quote:
			quote = 0
		case quote != 0:
			word.WriteRune(r)
		case r == '\'' || r == '"':
			quote, inWord = r, true
		case r == ' ':
			if inWord {
				words = append(words, word.String())
				word.Reset()
				inWord = false
			}
		default:
			word.WriteRune(r)
			inWord = true
		}
	}
	if quote != 0 {
		return nil, fmt.Errorf("an unclosed %c", quote)
	}
	if inWord {
		words = append(words, word.String())
	}
	return words, nil
}

// TestHelpExamplesParse checks each command's example with the command's
// own flag set and the arguments help --json gives it.
func TestHelpExamplesParse(t *testing.T) {
	doc, err := HelpDocument(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range doc.Commands {
		if c.Example == "" {
			t.Errorf("%s has no example", c.Name)
			continue
		}
		words, err := shellWords(c.Example)
		prefix := append([]string{"looprail"}, strings.Fields(c.Name)...)
		if err != nil || len(words) < len(prefix) || !slices.Equal(words[:len(prefix)], prefix) {
			t.Errorf("%s: the example %q does not call it (%v)", c.Name, c.Example, err)
			continue
		}
		args, err := pairSets(words[len(prefix):])
		if err != nil {
			t.Errorf("%s: %q: %v", c.Name, c.Example, err)
			continue
		}
		var pos []string
		if fs := commandFlags(context.Background(), c.Name); fs != nil {
			if pos, err = parseFlags(fs, args); err != nil {
				t.Errorf("%s: %q does not parse", c.Name, c.Example)
				continue
			}
			checkExampleFlags(t, c, args)
		} else {
			pos = args
		}
		checkExampleArguments(t, c, pos)
	}
}

func checkExampleArguments(t *testing.T, c CommandDoc, pos []string) {
	t.Helper()
	required, variadic := 0, false
	for _, a := range c.Arguments {
		if a.Required {
			required++
		}
		variadic = variadic || a.Variadic
	}
	if len(pos) < required || (!variadic && len(pos) > len(c.Arguments)) {
		t.Errorf("%s: %q gives %d arguments, and it takes %d to %d", c.Name, c.Example, len(pos), required, len(c.Arguments))
		return
	}
	for i, a := range c.Arguments {
		if i < len(pos) && len(a.Choices) > 0 && !slices.Contains(a.Choices, pos[i]) {
			t.Errorf("%s: %q gives %s %q, not one of %v", c.Name, c.Example, a.Name, pos[i], a.Choices)
		}
	}
}

// checkExampleFlags checks the flags args passes against the conflicts and
// needs help --json gives them.
func checkExampleFlags(t *testing.T, c CommandDoc, args []string) {
	t.Helper()
	var passed []string
	for _, a := range args {
		if name, ok := strings.CutPrefix(a, "--"); ok {
			name, _, _ = strings.Cut(name, "=")
			passed = append(passed, "--"+name)
		}
	}
	for _, f := range c.Flags {
		if !slices.Contains(passed, f.Name) {
			continue
		}
		for _, other := range f.ConflictsWith {
			if slices.Contains(passed, other) {
				t.Errorf("%s: %q passes %s with %s", c.Name, c.Example, f.Name, other)
			}
		}
		if len(f.Requires) > 0 && !slices.ContainsFunc(f.Requires, func(r string) bool { return slices.Contains(passed, r) }) {
			t.Errorf("%s: %q passes %s without one of %v", c.Name, c.Example, f.Name, f.Requires)
		}
		if f.Deprecated {
			t.Errorf("%s: %q passes the deprecated %s", c.Name, c.Example, f.Name)
		}
	}
}
