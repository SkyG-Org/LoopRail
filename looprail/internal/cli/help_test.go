package cli

import (
	"strings"
	"testing"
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
		if code != 0 || !strings.Contains(out, "looprail "+c.path) || !strings.Contains(out, "Usage:") {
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
