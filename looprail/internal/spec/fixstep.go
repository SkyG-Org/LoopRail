package spec

import (
	"fmt"
	"maps"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec/tmpl"
)

// FixStep is a fix step the operator proposed after the step failed failed,
// which a person chose to run, as LRP-0025 specifies: a step of this run
// only, outside the file and its needs. A shell fix runs commands and an
// agent fix gives brief to agent, with set over it. Both run in failed's
// working folder with its env. Their text is taken as written: a {{ }} in it
// is no reference.
func FixStep(name, kind, description string, commands []string, brief string, failed *Step, agent *Agent, set *AgentSet) (*Step, error) {
	s := &Step{Kind: kind, Description: description, Name: name, Field: "step." + name,
		Cwd: failed.Cwd, CwdT: failed.CwdT, Env: maps.Clone(failed.Env), EnvRefs: failed.EnvRefs}
	switch kind {
	case KindShell:
		if len(commands) == 0 {
			return nil, fmt.Errorf("the fix step %s has no command", name)
		}
		s.Run = commands
		for _, c := range commands {
			s.Commands = append(s.Commands, verbatim(c))
		}
	case KindAgent:
		if brief == "" {
			return nil, fmt.Errorf("the fix step %s has no brief", name)
		}
		if agent == nil {
			return nil, fmt.Errorf("the fix step %s has no agent to run it", name)
		}
		s.Agent, s.Set, s.BriefText, s.BriefT = agent, set, brief, verbatim(brief)
	default:
		return nil, fmt.Errorf("the fix step %s is a %q step; a fix step is a shell or an agent step", name, kind)
	}
	return s, nil
}

func verbatim(text string) tmpl.Template {
	return tmpl.Template{{Text: text}}
}
