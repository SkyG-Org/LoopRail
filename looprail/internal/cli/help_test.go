package cli

import (
	"bytes"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/ui"
)

func TestHelpCoversEveryCommand(t *testing.T) {
	code, overview, _ := runCLI(t, "help")
	if code != 0 {
		t.Fatalf("help: exit %d", code)
	}
	for _, c := range listedCommands() {
		if !strings.Contains(overview, c.path+" ") {
			t.Errorf("the overview has no %s", c.path)
		}
		code, out, _ := runCLI(t, append([]string{"help"}, strings.Fields(c.path)...)...)
		if code != 0 || !strings.Contains(out, "looprail "+c.path) || !strings.Contains(out, "\nUsage\n") {
			t.Errorf("help %s: exit %d, %q", c.path, code, out)
		}
	}
	for _, path := range []string{completeCommand, "hook"} {
		if n := commandNode(path); strings.Contains(overview, n.summary) {
			t.Errorf("the overview has %s", path)
		}
	}
	if code, _, errOut := runCLI(t, "help", "nope"); code != 2 || !strings.Contains(errOut, `"nope" is not a command`) {
		t.Errorf("help nope: exit %d, %q", code, errOut)
	}
	if code, _, errOut := runCLI(t, "help", "runs", "nope"); code != 2 || !strings.Contains(errOut, `"runs nope" is not a command`) {
		t.Errorf("help runs nope: exit %d, %q", code, errOut)
	}
}

func TestHelpPrintsTheDetailsAndTheExample(t *testing.T) {
	c := commandNode("run")
	code, out, _ := runCLI(t, "help", "run")
	if code != 0 {
		t.Fatalf("help run: exit %d", code)
	}
	flat := strings.Join(strings.Fields(out), "")
	for _, d := range c.details {
		if !strings.Contains(flat, strings.Join(strings.Fields(d), "")) {
			t.Errorf("help run has no %q:\n%s", d, out)
		}
	}
	if !strings.Contains(out, c.example) {
		t.Errorf("help run has no example %q:\n%s", c.example, out)
	}
}

func TestFlagErrorPointsAtHelp(t *testing.T) {
	code, out, errOut := runCLI(t, "list", "--nope")
	if code != 2 || out != "" || errOut != "looprail: flag provided but not defined: -nope\nRun looprail help list for its flags.\n" {
		t.Errorf("exit %d, stdout %q, stderr %q", code, out, errOut)
	}
}

// A usage error prints the command's usage line from its node.
func TestUsageErrorIsTheNodesUsage(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"runs", "extra"}, "looprail: usage: looprail runs [flags]\n"},
		{[]string{"runs", "resume", "a", "b"}, "looprail: usage: looprail runs resume [flags] [--web | --web2 | --tui | --std | --detach] [run]\n"},
		{[]string{"hook"}, "looprail: usage: looprail hook post-tool-use\n"},
		{[]string{"hook", "nope"}, "looprail: usage: looprail hook post-tool-use\n"},
		{[]string{"completion", "tcsh"}, "looprail: usage: looprail completion <bash|zsh|fish|nushell>\n"},
	} {
		code, out, errOut := runCLI(t, tc.args...)
		if code != 2 || out != "" || errOut != tc.want {
			t.Errorf("%v: exit %d, stdout %q, stderr %q, want %q", tc.args, code, out, errOut, tc.want)
		}
	}
}

var sgr = regexp.MustCompile("\x1b\\[[0-9;]*m")

// hasRun says whether want's words come in out's words, one after the
// other: wrapping broke the text only between words.
func hasRun(out []string, want string) bool {
	w := strings.Fields(want)
	for i := 0; i+len(w) <= len(out); i++ {
		if slices.Equal(out[i:i+len(w)], w) {
			return true
		}
	}
	return false
}

// A command's help fits the width without breaking a word, a --flag
// included, lists what help --json gives in its sections, and draws the
// same lines plain as in colour.
func TestCommandHelpFitsTheWidth(t *testing.T) {
	doc, err := helpDocument("run")
	if err != nil {
		t.Fatal(err)
	}
	cmd := doc.Commands[0]
	for _, width := range []int{60, 80, 120} {
		var plain, color bytes.Buffer
		drawCommandHelp(&ui.Out{W: &plain, Width: width}, commandNode("run"))
		drawCommandHelp(&ui.Out{W: &color, Terminal: true, Color: true, Width: width}, commandNode("run"))
		out := plain.String()
		if bytes.IndexByte(plain.Bytes(), 0x1b) >= 0 {
			t.Errorf("width %d: plain help holds an escape", width)
		}
		if got := strings.ReplaceAll(sgr.ReplaceAllString(color.String(), ""), ui.Dot.Glyph, ui.Dot.Plain); got != out || got == color.String() {
			t.Errorf("width %d: coloured help has no colour or other lines than plain:\n%s\nplain:\n%s", width, got, out)
		}
		for _, l := range strings.Split(out, "\n") {
			if ui.Width(l) > width {
				t.Errorf("width %d: line of %d columns: %q", width, ui.Width(l), l)
			}
		}
		at := -1
		for _, h := range []string{"Usage", "Example", "Arguments", "Flags", "Exit codes"} {
			i := strings.Index(out, "\n"+h+"\n")
			if i <= at {
				t.Errorf("width %d: section %s is missing or out of order", width, h)
			}
			at = i
		}
		words := strings.Fields(out)
		texts := slices.Clone(cmd.Details)
		for _, a := range cmd.Arguments {
			texts = append(texts, a.Name+" optional "+a.Description)
		}
		for _, f := range cmd.Flags {
			texts = append(texts, f.Description)
			if !slices.ContainsFunc(words, func(w string) bool { return strings.HasPrefix(w, f.Name) }) {
				t.Errorf("width %d: %s is not whole in the help", width, f.Name)
			}
		}
		for _, e := range cmd.ExitCodes {
			texts = append(texts, fmt.Sprintf("%d %s", e.Code, e.Meaning))
		}
		for _, text := range texts {
			if !hasRun(words, text) {
				t.Errorf("width %d: the help has no %q:\n%s", width, text, out)
			}
		}
	}
}

// The colour comes from the environment the command gets: into a buffer,
// with no FORCE_COLOR or with NO_COLOR, help holds the same lines and no
// escape.
func TestHelpColourFollowsTheEnvironment(t *testing.T) {
	_, piped, _ := runCLI(t, "help", "run")
	t.Setenv("FORCE_COLOR", "1")
	_, forced, _ := runCLI(t, "help", "run")
	if !strings.Contains(forced, "\x1b[") {
		t.Errorf("FORCE_COLOR: help holds no escape")
	}
	t.Setenv("NO_COLOR", "1")
	_, noColor, _ := runCLI(t, "help", "run")
	if strings.Contains(piped, "\x1b") || noColor != piped {
		t.Errorf("piped or NO_COLOR help differs or holds an escape:\n%q\n%q", piped, noColor)
	}
}
