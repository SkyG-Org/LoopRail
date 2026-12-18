// Package harnessauth signs in to the agent harnesses a looprail file's
// agents run on, the way mcpauth signs in to its MCP servers, but with
// looprail no OAuth client: each harness keeps its own tokens, and looprail
// drives the sign-in the harness advertises over ACP, initialize's
// authMethods then authenticate, through the authorize form an Asker shows.
//
// An agent method signs in through the harness itself: a browser shim
// first on its PATH, and as $BROWSER, catches the link it opens, for the
// form to show. A terminal method runs the harness's login command in a
// pseudo-terminal, whose last lines the form shows and into which a
// person's input is typed. A paste and an input reach the sign-in through
// its intake, a loopback address, and never a run's replies. Either way a
// session/new then checks the harness took the sign-in.
//
// Records of what each check found are kept per command in the harnesses
// folder of the auth folder, readable by the owner only, and hold no
// secret. One sign-in per harness runs at a time across processes.
//
// It imports nothing under internal/run/ or internal/front/.
package harnessauth

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/agent/harness"
	"github.com/SkyG-Org/Looprail/looprail/internal/mcpauth"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// Asker shows the authorize form to a person and takes their answers, as
// for a sign-in to MCP servers.
type Asker = mcpauth.Asker

// ErrDeclined is a sign-in a person cancelled.
var ErrDeclined = mcpauth.ErrDeclined

// Harness is one harness to sign in to: the command that starts it, and
// the named agents that run on it.
type Harness struct {
	// Name is the harness as a person knows it: its provider, or the first
	// word of its command.
	Name    string
	Command []string
	Agents  []string
	// Skippable says each of its agents has a row on another harness.
	Skippable bool
}

// Key is the harness's record.
func (h Harness) Key() string { return Key(h.Command) }

// Of are the distinct harnesses the agents of f's steps, overrides and
// operator run on, in the order the file names them. A row whose harness
// does not resolve is left out: its step fails as it starts.
func Of(f *spec.File) []Harness {
	var names []string
	add := func(a *spec.Agent) {
		if a != nil && a.Name != "" && !slices.Contains(names, a.Name) {
			names = append(names, a.Name)
		}
	}
	for _, s := range f.Steps {
		add(s.Agent)
		for _, o := range s.Override {
			add(o.Agent)
		}
	}
	if f.Operator != nil && f.OperatorEnabled() {
		add(f.Operator.Agent)
	}
	commands := Commands(f)
	var out []Harness
	keys := map[string][]string{}
	for _, name := range names {
		named := f.NamedAgent(name)
		if named == nil {
			continue
		}
		keys[name] = rowKeys(named, commands)
		for _, i := range named.Rows() {
			if i < 0 || i >= len(named.LLM) {
				continue
			}
			row := named.Row(i)
			argv, err := harness.ResolveCommand(row.Provider, row.Command, commands)
			if err != nil {
				continue
			}
			key := Key(argv)
			j := slices.IndexFunc(out, func(h Harness) bool { return h.Key() == key })
			if j < 0 {
				out = append(out, Harness{Name: Name(row, argv), Command: argv})
				j = len(out) - 1
			}
			if !slices.Contains(out[j].Agents, name) {
				out[j].Agents = append(out[j].Agents, name)
			}
		}
	}
	for i := range out {
		out[i].Skippable = len(out[i].Agents) > 0
		for _, name := range out[i].Agents {
			if len(keys[name]) < 2 {
				out[i].Skippable = false
			}
		}
	}
	return out
}

// Commands are the commands of f's [harnesses], by name, as
// harness.ResolveCommand takes them.
func Commands(f *spec.File) map[string][]string {
	if f == nil {
		return nil
	}
	out := make(map[string][]string, len(f.Harnesses))
	for name, h := range f.Harnesses {
		out[name] = h.Command
	}
	return out
}

// Name is the harness row runs on, which argv starts, as a person knows
// it: its provider, or the first word of its command.
func Name(row spec.LLM, argv []string) string {
	if row.Provider != "" && len(row.Command) == 0 {
		return row.Provider
	}
	return filepath.Base(argv[0])
}

// Elsewhere says named has a row it may run on, on a harness other than
// the one argv starts: a person may skip signing in to that one.
func Elsewhere(named *spec.NamedAgent, argv []string, commands map[string][]string) bool {
	key := Key(argv)
	return slices.ContainsFunc(rowKeys(named, commands), func(k string) bool { return k != key })
}

// rowKeys are the records of the distinct harnesses named's rows run on.
// A row whose harness does not resolve is left out.
func rowKeys(named *spec.NamedAgent, commands map[string][]string) []string {
	var out []string
	for _, i := range named.Rows() {
		if i < 0 || i >= len(named.LLM) {
			continue
		}
		row := named.Row(i)
		argv, err := harness.ResolveCommand(row.Provider, row.Command, commands)
		if err != nil {
			continue
		}
		if key := Key(argv); !slices.Contains(out, key) {
			out = append(out, key)
		}
	}
	return out
}

// hints are how to sign in to each built-in harness outside looprail, by
// the first word of its command. Checked against the help of claude
// 2.1.332, codex-cli 0.172.0, grok 1.0.77, goose 1.60.2 and pi 1.5.2. pi's
// own sign-in, which asks for the provider, is its /login, typed in pi and
// not on its command line.
var hints = map[string]string{
	"claude-agent-acp": "claude auth login",
	"codex-acp":        "codex login",
	"grok":             "grok login",
	"goose":            "goose configure",
	"pi-acp":           "run pi, then /login",
}

// Hint is how to sign in to the harness argv starts outside looprail: its
// own login command, which doctor knows for the built-in harnesses, else
// a plain word, or "" with no command.
func Hint(argv []string) string {
	if len(argv) == 0 {
		return ""
	}
	bin := filepath.Base(argv[0])
	if h, ok := hints[bin]; ok {
		return h
	}
	return "sign in to " + bin
}

// KnownHint is the login command of a built-in harness by the first word
// of its command, "" for another.
func KnownHint(bin string) string {
	return hints[filepath.Base(bin)]
}

// Usable are the methods looprail can sign in with: those of type agent
// and terminal.
func Usable(methods []harness.AuthMethod) []harness.AuthMethod {
	return slices.DeleteFunc(slices.Clone(methods), func(m harness.AuthMethod) bool {
		return m.Type != harness.AuthAgent && m.Type != harness.AuthTerminal
	})
}

// Label is a harness as a run's error names it.
func (h Harness) Label() string {
	label := h.Name
	if len(h.Agents) > 0 {
		label += " (agent " + strings.Join(h.Agents, ", ") + ")"
	}
	return label
}
