package cli

import (
	"context"
	"io"
	"strings"
	"testing"
)

func TestHelpCoversEveryCommand(t *testing.T) {
	code, overview, _ := runCLI(t, "help")
	if code != 0 {
		t.Fatalf("help: exit %d", code)
	}
	for _, g := range commandGroups {
		for _, c := range g.commands {
			if !strings.Contains(overview, c.name+" ") {
				t.Errorf("the overview has no %s", c.name)
			}
			code, out, _ := runCLI(t, append([]string{"help"}, strings.Fields(c.name)...)...)
			if code != 0 || !strings.Contains(out, "looprail "+c.name) || !strings.Contains(out, "Usage:") {
				t.Errorf("help %s: exit %d, %q", c.name, code, out)
			}
		}
	}
	if code, _, errOut := runCLI(t, "help", "nope"); code != 2 || !strings.Contains(errOut, `"nope" is not a command`) {
		t.Errorf("help nope: exit %d, %q", code, errOut)
	}
}

func TestHelpPrintsTheDetailsAndTheExample(t *testing.T) {
	c, _ := findCommand("run")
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

func TestEveryCommandIsInTheHelp(t *testing.T) {
	for _, name := range []string{"run", "doctor", "validate", "render", "list", "status", "runs", "mcp", "install", "statusline", "spec", "version"} {
		if _, ok := findCommand(name); !ok {
			t.Errorf("%s has no help", name)
		}
		if code := Run(context.Background(), []string{name, "--no-such-flag"}, strings.NewReader(""), io.Discard, io.Discard); name != "version" && code != 2 {
			t.Errorf("%s --no-such-flag: exit %d", name, code)
		}
	}
}

func TestFlagErrorPointsAtHelp(t *testing.T) {
	code, out, errOut := runCLI(t, "list", "--nope")
	if code != 2 || out != "" || errOut != "looprail: flag provided but not defined: -nope\nRun looprail help list for its flags.\n" {
		t.Errorf("exit %d, stdout %q, stderr %q", code, out, errOut)
	}
}
