package cli

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// flagRuleBase is how the test runs one command with the flags a rule of
// its node names, on a valid base invocation.
type flagRuleBase struct {
	// values is the value of each non-bool flag the rules name.
	values map[string]string
	// refuse runs the command with flags, and returns its exit code and
	// stderr. It starts nothing even when the command takes the flags.
	refuse func(t *testing.T, flags []string) (int, string)
	// allow runs flags where it is cheap, and returns why the command
	// refused them, empty when it did not. skip is set instead when the
	// flags would serve a page or start a run, and says so.
	allow func(t *testing.T, flags []string) (refusal, skip string)
	// messages is what stderr holds when the command refuses a rule: by
	// "a/b" for a conflicting pair and by the flag for a requires entry,
	// and "*" for every rule of the command.
	messages map[string]string
}

func (b flagRuleBase) message(rule string) string {
	if m, ok := b.messages[rule]; ok {
		return m
	}
	return b.messages["*"]
}

// flagRuleBases holds the base invocation of every command whose
// node has a conflicts or requires entry.
func flagRuleBases(t *testing.T) map[string]flagRuleBase {
	wf := writeRenderLooprail(t)
	runDir := filepath.Join(t.TempDir(), "state-run")
	if err := os.CopyFS(runDir, os.DirFS(stateRunDir)); err != nil {
		t.Fatal(err)
	}
	page := filepath.Join(t.TempDir(), "page.html")
	return map[string]flagRuleBase{
		"run": {
			values: map[string]string{"addr": "127.0.0.1:0", "redo": "plan"},
			// parseRunArgs goes first, so a run that takes the flags starts
			// nothing; only one it refuses goes through the command.
			refuse: func(t *testing.T, flags []string) (int, string) {
				if _, err := parseRunArgs(append(slices.Clone(flags), wf), io.Discard); err == nil {
					return 0, ""
				}
				code, _, errOut := runCLI(t, append(append([]string{"run"}, flags...), wf)...)
				return code, errOut
			},
			allow: func(t *testing.T, flags []string) (string, string) {
				if _, err := parseRunArgs(append(slices.Clone(flags), wf), io.Discard); err != nil {
					return err.Error(), ""
				}
				return "", ""
			},
			messages: map[string]string{
				"*":                "looprail: " + errModeConflict.Error(),
				"continue/fresh":   "looprail: pass --continue or --fresh, not both",
				"continue/migrate": "looprail: --migrate does not go with --continue: a run does not continue across a major, so start it over with --fresh",
				"addr":             "looprail: --addr goes with --web",
				"force":            "looprail: --force goes with --continue",
				"redo":             "looprail: --redo goes with --continue",
				"offer-migrate":    "looprail: --offer-migrate goes with --std",
				"stop-with-parent": "looprail: --stop-with-parent goes with --std",

				"offer-migrate/migrate":    "looprail: --offer-migrate does not go with --migrate",
				"offer-migrate/yes":        "looprail: --offer-migrate does not go with --yes",
				"offer-migrate/unattended": "looprail: --offer-migrate does not go with --unattended",
				"offer-migrate/continue":   "looprail: --offer-migrate does not go with --continue",
			},
		},
		"runs resume": {
			values: map[string]string{"addr": "127.0.0.1:0"},
			// No run has the name, so a resume that takes the flags fails,
			// past them, on finding no run with a checkpoint to continue.
			refuse: func(t *testing.T, flags []string) (int, string) {
				code, _, errOut := runCLI(t, append(append([]string{"runs", "resume", "--dir", t.TempDir()}, flags...), "flag-rule-no-such-run")...)
				return code, errOut
			},
			allow: func(t *testing.T, flags []string) (string, string) {
				_, _, errOut := runCLI(t, append(append([]string{"runs", "resume", "--dir", t.TempDir()}, flags...), "flag-rule-no-such-run")...)
				if !strings.Contains(errOut, "checkpoint") {
					return errOut, ""
				}
				return "", ""
			},
			messages: map[string]string{"*": "looprail: " + errModeConflict.Error(), "addr": "looprail: --addr goes with --web", "stop-with-parent": "looprail: --stop-with-parent goes with --std", "json": "looprail: --json goes with --detach"},
		},
		"runs status": {
			values: map[string]string{"addr": "127.0.0.1:0"},
			// The context is over and no listener opens, so a status that
			// takes the flags neither follows the run nor serves a page.
			refuse: func(t *testing.T, flags []string) (int, string) {
				ctx, cancel := context.WithCancel(context.Background())
				cancel()
				var out, errOut bytes.Buffer
				h := webHooks{
					open:   func(string) error { return errors.New("flagRule: no browser") },
					listen: func(string, string) (net.Listener, error) { return nil, errors.New("flagRule: no listener") },
				}
				code := statusWith(ctx, append(slices.Clone(flags), runDir), strings.NewReader(""), &out, &errOut, h)
				return code, errOut.String()
			},
			allow: func(t *testing.T, flags []string) (string, string) {
				if slices.Contains(flags, "--web") {
					return "", "runs status --web serves a page until the run ends"
				}
				if code, _, errOut := runCLI(t, append(append([]string{"runs", "status"}, flags...), runDir)...); code != 0 {
					return fmt.Sprintf("exit %d: %s", code, errOut), ""
				}
				return "", ""
			},
			messages: map[string]string{"*": "looprail: usage: looprail runs status"},
		},
		"login": {
			// No harness has the command, so a login that takes the flags
			// fails, past them, on a harness that does not start.
			refuse: func(t *testing.T, flags []string) (int, string) {
				code, _, errOut := runCLI(t, append(append([]string{"login"}, flags...), "--", "flag-rule-no-such-harness")...)
				return code, errOut
			},
			allow: func(t *testing.T, flags []string) (string, string) {
				if code, _, errOut := runCLI(t, append(append([]string{"login"}, flags...), "--", "flag-rule-no-such-harness")...); code != 1 {
					return fmt.Sprintf("exit %d: %s", code, errOut), ""
				}
				return "", ""
			},
			messages: map[string]string{"*": "looprail: login takes --status or --logout, not both"},
		},
		"render": {
			values: map[string]string{"out": page},
			refuse: func(t *testing.T, flags []string) (int, string) {
				code, _, errOut := runCLI(t, append(append([]string{"render"}, flags...), wf)...)
				return code, errOut
			},
			allow: func(t *testing.T, flags []string) (string, string) {
				if code, _, errOut := runCLI(t, append(append([]string{"render"}, flags...), wf)...); code != 0 {
					return fmt.Sprintf("exit %d: %s", code, errOut), ""
				}
				return "", ""
			},
			messages: map[string]string{"*": "looprail: render takes --raw or --out, not both"},
		},
		"spec": {
			refuse: func(t *testing.T, flags []string) (int, string) {
				code, _, errOut := runCLI(t, append([]string{"spec"}, flags...)...)
				return code, errOut
			},
			allow: func(t *testing.T, flags []string) (string, string) {
				if code, _, errOut := runCLI(t, append([]string{"spec"}, flags...)...); code != 0 {
					return fmt.Sprintf("exit %d: %s", code, errOut), ""
				}
				return "", ""
			},
			messages: map[string]string{"*": "looprail: spec takes one page, --all, --json or --std"},
		},
	}
}

// flagRuleArgs is the arguments of the flags names, each non-bool one with
// its value from base.
func flagRuleArgs(t *testing.T, fs *flag.FlagSet, base flagRuleBase, names ...string) []string {
	t.Helper()
	var args []string
	for _, name := range names {
		f := fs.Lookup(name)
		if f == nil {
			t.Fatalf("the node names --%s, which the command has no flag for", name)
		}
		if b, ok := f.Value.(interface{ IsBoolFlag() bool }); ok && b.IsBoolFlag() {
			args = append(args, "--"+name)
			continue
		}
		v, ok := base.values[name]
		if !ok {
			t.Fatalf("--%s takes a value and flagRuleBases gives it none", name)
		}
		args = append(args, "--"+name, v)
	}
	return args
}

// flagRuleWithNeeds is name with the first flag it requires, if any, so
// that it may be given without breaking a requires entry.
func flagRuleWithNeeds(d *node, name string) []string {
	if needs := d.requires[name]; len(needs) > 0 {
		return []string{name, needs[0]}
	}
	return []string{name}
}

func flagRuleRefused(t *testing.T, base flagRuleBase, rule string, args []string) {
	t.Helper()
	code, errOut := base.refuse(t, args)
	if code != 2 {
		t.Errorf("%v: exit %d, want 2; stderr %q", args, code, errOut)
	}
	if want := base.message(rule); want != "" && !strings.Contains(errOut, want) {
		t.Errorf("%v: stderr %q, want it to hold %q", args, errOut, want)
	}
}

func flagRuleAllowed(t *testing.T, base flagRuleBase, args []string) {
	t.Helper()
	refusal, skip := base.allow(t, args)
	if skip != "" {
		t.Logf("%v not run: %s", args, skip)
		return
	}
	if refusal != "" {
		t.Errorf("%v: refused, want it taken: %s", args, refusal)
	}
}

// TestHelpJSONFlagRulesMatchTheCommands runs every conflicts pair and every
// requires entry of each node, which help --json prints as
// conflicts_with and requires, against the command, which must refuse it
// and take each side of it alone.
func TestHelpJSONFlagRulesMatchTheCommands(t *testing.T) {
	bases := flagRuleBases(t)
	for _, d := range allNodes() {
		name := d.path
		if len(d.conflicts) == 0 && len(d.requires) == 0 {
			continue
		}
		base, ok := bases[name]
		if !ok {
			t.Errorf("%s has conflicts or requires in its node and no base invocation in flagRuleBases", name)
			continue
		}
		fs := commandNode(name).flagSet()
		if !hasFlags(fs) {
			t.Errorf("%s has conflicts or requires in its node and no flags", name)
			continue
		}
		t.Run(name, func(t *testing.T) {
			for _, set := range d.conflicts {
				for i, a := range set {
					for _, b := range set[i+1:] {
						rule := a + "/" + b
						t.Run(rule, func(t *testing.T) {
							flagRuleRefused(t, base, rule, flagRuleArgs(t, fs, base, a, b))
							flagRuleAllowed(t, base, flagRuleArgs(t, fs, base, flagRuleWithNeeds(d, a)...))
							flagRuleAllowed(t, base, flagRuleArgs(t, fs, base, flagRuleWithNeeds(d, b)...))
						})
					}
				}
			}
			for _, flagName := range slices.Sorted(maps.Keys(d.requires)) {
				t.Run(flagName, func(t *testing.T) {
					flagRuleRefused(t, base, flagName, flagRuleArgs(t, fs, base, flagName))
					for _, need := range d.requires[flagName] {
						flagRuleAllowed(t, base, flagRuleArgs(t, fs, base, flagName, need))
					}
				})
			}
		})
	}
}

// TestHelpJSONRepeatableFlagsAreTheFuncFlags pins repeatable to the flags
// registered with fs.Func, whose value is not a flag.Getter: those, and
// only those, say (repeatable) in their usage and repeatable in help --json.
func TestHelpJSONRepeatableFlagsAreTheFuncFlags(t *testing.T) {
	doc := helpJSONDoc(t, "--json")
	printed := map[string]map[string]bool{}
	for _, c := range doc.Commands {
		printed[c.Name] = map[string]bool{}
		for _, f := range c.Flags {
			printed[c.Name][f.Name] = f.Repeatable
		}
	}
	funcFlags := map[string][]string{}
	for _, name := range commandNames() {
		commandNode(name).flagSet().VisitAll(func(f *flag.Flag) {
			_, getter := f.Value.(flag.Getter)
			isFunc := !getter
			if isFunc {
				funcFlags[name] = append(funcFlags[name], f.Name)
			}
			if said := strings.Contains(f.Usage, "(repeatable)"); said != isFunc {
				t.Errorf("%s --%s: registered with fs.Func %v, but (repeatable) in its usage %v", name, f.Name, isFunc, said)
			}
			got, ok := printed[name]["--"+f.Name]
			switch {
			case !ok:
				t.Errorf("%s --%s: missing from help --json", name, f.Name)
			case got != isFunc:
				t.Errorf("%s --%s: help --json says repeatable %v, want %v", name, f.Name, got, isFunc)
			}
		})
	}
	want := []string{"kind-limit", "limit", "redo", "set", "set-file"}
	if got := slices.Sorted(slices.Values(funcFlags["run"])); !slices.Equal(got, want) {
		t.Errorf("run's fs.Func flags are %v, want %v", got, want)
	}
}

// TestRunRepeatableFlagsKeepEveryValue proves run's repeatable flags by
// what parseRunArgs keeps: every value given, not the last.
func TestRunRepeatableFlagsKeepEveryValue(t *testing.T) {
	dir := t.TempDir()
	first, second := filepath.Join(dir, "first.json"), filepath.Join(dir, "second.json")
	writeFile(t, first, `{"c": ["idle_limit=3m"]}`)
	writeFile(t, second, `{"d": ["idle_limit=4m"]}`)
	opts, err := parseRunArgs([]string{
		"--limit", "shell=1", "--limit", "agent.claude=2",
		"--kind-limit", "agent=3", "--kind-limit", "shell=4",
		"--continue", "--redo", "plan", "--redo", "review",
		"--set", "a", "idle_limit=1m", "--set", "b", "idle_limit=2m",
		"--set-file", first, "--set-file", second,
		"wf.toml",
	}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if want := map[string]int{"shell": 1, "agent.claude": 2}; !maps.Equal(opts.limits, want) {
		t.Errorf("--limit kept %v, want %v", opts.limits, want)
	}
	if want := map[string]int{"agent": 3, "shell": 4}; !maps.Equal(opts.kinds, want) {
		t.Errorf("--kind-limit kept %v, want %v", opts.kinds, want)
	}
	if want := []string{"plan", "review"}; !slices.Equal(opts.redo, want) {
		t.Errorf("--redo kept %v, want %v", opts.redo, want)
	}
	if got, want := slices.Sorted(maps.Keys(opts.sets)), []string{"a", "b", "c", "d"}; !slices.Equal(got, want) {
		t.Errorf("--set and --set-file kept the steps %v, want %v", got, want)
	}
	if want := []string{first, second}; !slices.Equal(opts.setFiles, want) {
		t.Errorf("--set-file kept %v, want %v", opts.setFiles, want)
	}
}
