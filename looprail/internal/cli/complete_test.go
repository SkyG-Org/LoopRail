package cli

import (
	"bytes"
	"context"
	"flag"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/docgen/specdoc"
	"github.com/SkyG-Org/Looprail/looprail/internal/userconfig"
)

// completed is what __complete printed: the candidates, their
// descriptions, and the directive, empty without the protocol.
type completed struct {
	values, abouts []string
	offer          string
}

// completeIn runs __complete with the words in env, in the protocol or
// not, and checks it exits 0 with nothing on stderr.
func completeIn(t *testing.T, env environ, protocol bool, words ...string) completed {
	t.Helper()
	if protocol {
		env.vars = append(slices.Clone(env.vars), completeProtocolEnv+"="+completeProtocol)
	}
	var out, errOut bytes.Buffer
	code := run(context.Background(), env, append([]string{completeCommand}, words...), strings.NewReader(""), &out, &errOut)
	if code != 0 || errOut.Len() > 0 {
		t.Fatalf("__complete %q: exit %d, stderr %q", words, code, errOut.String())
	}
	var c completed
	lines := strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")
	if out.Len() == 0 {
		lines = nil
	}
	if protocol {
		if len(lines) == 0 {
			t.Fatalf("__complete %q printed no directive", words)
		}
		c.offer, lines = lines[len(lines)-1], lines[:len(lines)-1]
	}
	for _, line := range lines {
		value, about, tab := strings.Cut(line, "\t")
		if tab != protocol {
			t.Fatalf("__complete %q, protocol %v: line %q", words, protocol, line)
		}
		c.values, c.abouts = append(c.values, value), append(c.abouts, about)
	}
	return c
}

// completeFixture is a project and a home with looprails: the project's
// code.toml and ship.toml, named release, and the home's code.toml and
// tidy.json.
func completeFixture(t *testing.T) environ {
	t.Helper()
	project, home := t.TempDir(), t.TempDir()
	writeFile(t, filepath.Join(project, ".agents", "looprails", "code.toml"), "[metadata]\nname = \"code\"\n")
	writeFile(t, filepath.Join(project, ".agents", "looprails", "ship.toml"), "[metadata]\nname = \"release\"\n")
	writeFile(t, filepath.Join(project, ".agents", "looprails", "notes.md"), "not a looprail\n")
	writeFile(t, filepath.Join(project, ".agents", "looprails", "sub", "deep.toml"), "[metadata]\nname = \"deep\"\n")
	writeFile(t, filepath.Join(home, ".agents", "looprails", "code.toml"), "[metadata]\nname = \"code\"\n")
	writeFile(t, filepath.Join(home, ".agents", "looprails", "tidy.json"), `{"metadata":{"name":"tidy"}}`)
	return environ{vars: []string{"HOME=" + home}, wd: project}
}

var fixtureLooprails = []string{"code", "ship", "release", "tidy"}

// kindWant is what a value of kind completes to from an empty word in the
// fixture: the values, and the directive. A run id's values depend on the
// shared runs folder, so they are not checked here.
func kindWant(kind completeKind, choices []string) ([]string, string, bool) {
	switch kind {
	case completeChoices:
		return choices, string(offerNothing), true
	case completeSettingKey:
		return userconfig.Names(), string(offerNothing), true
	case completeSettingValue:
		return []string{"true", "false"}, string(offerNothing), true
	case completeLooprail:
		return fixtureLooprails, string(offerFiles), true
	case completeRunID:
		return nil, string(offerNothing), false
	case completeSpecPage:
		return specdoc.Names(), string(offerNothing), true
	case completeNotifyEvent:
		return notifyWords(), string(offerNothing), true
	case completeFile:
		return nil, string(offerFiles), true
	case completeFolder:
		return nil, string(offerFolders), true
	}
	return nil, string(offerNothing), true
}

// checkKind checks that words complete as kind does, in both protocols.
func checkKind(t *testing.T, env environ, what string, kind completeKind, choices, also []string, words ...string) {
	t.Helper()
	want, offer, exact := kindWant(kind, choices)
	want = append(slices.Clone(also), want...)
	for _, protocol := range []bool{false, true} {
		got := completeIn(t, env, protocol, words...)
		if exact && !slices.Equal(got.values, want) {
			t.Errorf("%s (%s), %q: %v, want %v", what, kind, words, got.values, want)
		}
		if protocol && got.offer != offer {
			t.Errorf("%s (%s), %q: directive %q, want %q", what, kind, words, got.offer, offer)
		}
	}
}

// TestCompleteEveryNode checks every node, flag and argument kind of the
// registry: each command is offered under its parent, and never a hidden
// one; each flag is offered with its usage; and each flag's value and each
// argument complete as their kind does, in both protocols.
func TestCompleteEveryNode(t *testing.T) {
	t.Parallel()
	env := completeFixture(t)
	for _, n := range allNodes() {
		words := strings.Fields(n.path)
		path, name := words[:len(words)-1], words[len(words)-1]
		got := completeIn(t, env, true, append(slices.Clone(path), name)...)
		i := slices.Index(got.values, name)
		switch {
		case !offered(n) && i >= 0:
			t.Errorf("%s is hidden, or holds no command, and is offered", n.path)
		case offered(n) && i < 0:
			t.Errorf("%s is not offered after %q: %v", n.path, path, got.values)
		case i >= 0 && got.abouts[i] != shortAbout(n.summary):
			t.Errorf("%s is described as %q", n.path, got.abouts[i])
		}
		if n.path == "help" || n.rawArgs {
			continue
		}
		if fs := n.flagSet(); fs != nil {
			fs.VisitAll(func(f *flag.Flag) {
				flagged := append(slices.Clone(words), "--"+f.Name)
				got := completeIn(t, env, true, flagged...)
				i := slices.Index(got.values, "--"+f.Name)
				if deprecated := slices.Contains(n.deprecated, f.Name); deprecated != (i < 0) || i >= 0 && got.abouts[i] == "" {
					t.Errorf("%s --%s: offered %v, deprecated %v", n.path, f.Name, got.values, deprecated)
				}
				if flagWords(fs, f.Name) == 0 {
					return
				}
				v := n.values[f.Name]
				checkKind(t, env, n.path+" --"+f.Name, v.complete, v.choices, nil, append(flagged, "")...)
			})
		}
		if n.run == nil {
			continue
		}
		var typed []string
		for i, a := range n.arguments {
			var children []string
			if i == 0 {
				for _, c := range n.children {
					if offered(c) {
						children = append(children, c.name)
					}
				}
			}
			args := append(slices.Concat(words, typed), "")
			checkKind(t, env, n.path+" "+a.name, a.complete, a.choices, children, args...)
			filler := "x"
			if a.complete == completeSettingKey {
				filler = "notify.detail"
			}
			typed = append(typed, filler)
		}
	}
}

func TestCompleteCases(t *testing.T) {
	t.Parallel()
	env := completeFixture(t)
	flagsOf := func(path string) []string {
		var out []string
		commandNode(path).flagSet().VisitAll(func(f *flag.Flag) {
			if !slices.Contains(commandNode(path).deprecated, f.Name) {
				out = append(out, "--"+f.Name)
			}
		})
		return out
	}
	var top []string
	for _, n := range built() {
		if offered(n) {
			top = append(top, n.name)
		}
	}
	for _, c := range []struct {
		words []string
		want  []string
		offer directive
	}{
		{[]string{""}, top, offerNothing},
		{[]string{"help", ""}, top, offerNothing},
		{[]string{"help", "runs", ""}, []string{"resume", "status", "answer", "ask", "reflect"}, offerNothing},
		{[]string{"run", ""}, fixtureLooprails, offerFiles},
		{[]string{"run", "co"}, []string{"code"}, offerFiles},
		{[]string{"run", "x/"}, nil, offerFiles},
		{[]string{"run", `x\`}, nil, offerFiles},
		{[]string{"run", "code.toml"}, nil, offerFiles},
		{[]string{"run", "ship.JSON"}, nil, offerFiles},
		{[]string{"run", "-"}, flagsOf("run"), offerFiles},
		{[]string{"run", "code", ""}, nil, offerNothing},
		{[]string{"run", "--yes", "code", ""}, nil, offerNothing},
		{[]string{"run", "--dir", "d", ""}, fixtureLooprails, offerFiles},
		{[]string{"run", "--set", "code", "model=x", ""}, fixtureLooprails, offerFiles},
		{[]string{"run", "--"}, flagsOf("run"), offerNothing},
		{[]string{"run", "--", ""}, fixtureLooprails, offerFiles},
		{[]string{"run", "--dir", ""}, nil, offerFolders},
		{[]string{"run", "--notify", "needs-input,-done.pa"}, []string{"needs-input,-done.passed"}, offerNothing},
		{[]string{"notify", ""}, []string{"on", "off", "detail", "command", "status", "test"}, offerNothing},
		{[]string{"config", ""}, configSubcommands, offerNothing},
		{[]string{"config", "set", "notify.events", "error,done.p"}, []string{"error,done.passed"}, offerNothing},
		{[]string{"completion", ""}, []string{"bash", "zsh", "fish", "nushell"}, offerNothing},
		{[]string{"install", "--auto-update=o"}, []string{"--auto-update=on", "--auto-update=off"}, offerNothing},
		{[]string{"install", "--auto-update", "=", "o"}, []string{"on", "off"}, offerNothing},
		{[]string{"install", "--auto-update", "="}, []string{"on", "off"}, offerNothing},
		{[]string{"spec", "kinds/ap"}, []string{"kinds/api"}, offerNothing},
		{[]string{"nope", ""}, nil, offerFiles},
	} {
		for _, protocol := range []bool{false, true} {
			got := completeIn(t, env, protocol, c.words...)
			if !slices.Equal(got.values, c.want) {
				t.Errorf("%q, protocol %v: %v, want %v", c.words, protocol, got.values, c.want)
			}
			if protocol && got.offer != string(c.offer) {
				t.Errorf("%q: directive %q, want %q", c.words, got.offer, c.offer)
			}
		}
	}
	got := completeIn(t, env, true, "run", "")
	for i, want := range []string{"project and home: 2 files, run asks which", "project: " + filepath.Join(".agents", "looprails", "ship.toml"), "project: " + filepath.Join(".agents", "looprails", "ship.toml"), "home: " + filepath.Join("~", ".agents", "looprails", "tidy.json")} {
		if got.abouts[i] != want {
			t.Errorf("run %s is described as %q, want %q", got.values[i], got.abouts[i], want)
		}
	}
}

// TestCompleteRunIDs checks a run id completes to the runs, newest first,
// each described by its state.
func TestCompleteRunIDs(t *testing.T) {
	p := t.TempDir()
	projectRuns(t, p)
	writeRun(t, p, "x-old", `{"loop":"x","started":"2026-11-09T09:00:00Z","exit":0,"steps":[]}`, false)
	writeRun(t, p, "x-new", `{"loop":"x","started":"2026-11-09T10:00:00Z","exit":1,"steps":[]}`, false)
	env := environ{vars: []string{"HOME=" + t.TempDir()}, wd: p}
	for _, words := range [][]string{{"status", ""}, {"status", "--dir", "x-"}, {"runs", "status", ""}, {"runs", "resume", ""}, {"answer", "--project", p, ""}, {"runs", "answer", "--project", p, ""}} {
		got := completeIn(t, env, true, words...)
		if !slices.Equal(got.values, []string{"x-new", "x-old"}) || !slices.Equal(got.abouts, []string{"failed (exit 1)", "passed"}) || got.offer != string(offerNothing) {
			t.Errorf("%q: %+v", words, got)
		}
	}
}

// TestCompleteNeverFails checks that with no home, in a folder it cannot
// read, __complete exits 0 with nothing on stderr.
func TestCompleteNeverFails(t *testing.T) {
	t.Parallel()
	if os.Getuid() == 0 {
		t.Skip("root reads every folder")
	}
	dir := t.TempDir()
	looprails := filepath.Join(dir, ".agents", "looprails")
	writeFile(t, filepath.Join(looprails, "code.toml"), "[metadata]\nname = \"code\"\n")
	if err := os.Chmod(looprails, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(looprails, 0o755) })
	env := environ{wd: dir}
	for _, protocol := range []bool{false, true} {
		if got := completeIn(t, env, protocol, "run", ""); len(got.values) > 0 {
			t.Errorf("an unreadable folder offers %v", got.values)
		}
		completeIn(t, env, protocol, "validate", "--set", "")
	}
	if got := completeIn(t, environ{wd: dir}, true, "config", "get", "notify.ev"); !slices.Equal(got.values, []string{"notify.events"}) {
		t.Errorf("with no home: %v", got.values)
	}
}

// TestCompletionNushell checks nushell's script, which nu also names, and
// that completion's help names the four shells.
func TestCompletionNushell(t *testing.T) {
	t.Parallel()
	code, nushell, _ := runCLI(t, "completion", "nushell")
	codeNu, nu, _ := runCLI(t, "completion", "nu")
	if code != 0 || codeNu != 0 || nushell != nu || !strings.Contains(nu, `extern "looprail" [...args: string@"nu-complete looprail"]`) {
		t.Errorf("completion nushell exits %d, nu %d:\n%s", code, codeNu, nu)
	}
	_, help, _ := runCLI(t, "help", "completion")
	for _, shell := range []string{"bash", "zsh", "fish", "nushell"} {
		if !strings.Contains(help, shell) {
			t.Errorf("completion's help does not name %s:\n%s", shell, help)
		}
	}
	if code, _, _ := runCLI(t, "completion", "elvish"); code != 2 {
		t.Errorf("completion elvish exits %d", code)
	}
}
