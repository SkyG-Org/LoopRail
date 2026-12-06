package kinds

import (
	"context"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/SkyG-Org/Looprail/looprail/internal/agent/harness"
	"github.com/SkyG-Org/Looprail/looprail/internal/redact"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// OutsideSpec is a session of an agent that is no step's, such as the run's
// operator: the named agent, started as a step's would be, with Servers as its only
// MCP servers. It is read-only but for the tools of those servers, and each
// file its harness reads through looprail has the run's secrets and text
// that looks like a secret hidden.
type OutsideSpec struct {
	File  *spec.File
	Agent *spec.Agent
	// Name is what the session is called in its errors.
	Name    string
	Cwd     string
	RunDir  string
	Servers []harness.MCPServer
	// Thought, Message and Tool hear what the session does, a chunk or a
	// line at a time, as a step's live view does. Any may be nil.
	Thought func(string)
	Message func(string)
	Tool    func(string)
	// OnTool hears each tool call start and end. OnContext hears each size
	// of the running turn's context, used, and of the model's whole window,
	// size, 0 when the harness does not say. OnCompaction hears each
	// compaction of the context, also one made between turns; its line is
	// in Stderr already. Any may be nil.
	OnTool       func(harness.ToolEvent)
	OnContext    func(used, size int)
	OnCompaction func(harness.Compaction)
	// Instead says what the session may use instead of a call it is
	// refused, as harness.Spec's Instead does. Nil says nothing more.
	Instead func(harness.RefusedCall) string
	// Stderr receives the harness's own output. Nil drops it.
	Stderr io.Writer
}

// Outside is a started OutsideSpec.
type Outside struct {
	s    *live
	hide func(string) string
	span int
}

// StartOutside starts the session of o.
func StartOutside(ctx context.Context, o OutsideSpec) (*Outside, error) {
	if o.Agent == nil {
		return nil, fmt.Errorf("%s has no agent", o.Name)
	}
	runDir, err := filepath.Abs(o.RunDir)
	if err != nil {
		return nil, err
	}
	t := &engine.Task{
		Step: &spec.Step{Name: o.Name, Kind: spec.KindAgent, Agent: o.Agent},
		File: o.File, RunDir: runDir, Cwd: o.Cwd, Output: o.Stderr,
		Thought: o.Thought, Message: o.Message, Tool: o.Tool,
		Spent: func(s engine.Spend) {
			if o.OnContext != nil && s.Context > 0 {
				o.OnContext(s.Context, s.Window)
			}
		},
	}
	names := make([]string, len(o.Servers))
	for i, m := range o.Servers {
		names[i] = m.Name
	}
	hide, span := fileSecrets(o.File, o.Servers)
	u := unit{t: t, log: newAgentLog(nil), runDir: runDir, servers: o.Servers, readOnly: true, serverTools: names, onTool: o.OnTool, onCompaction: o.OnCompaction,
		instead: o.Instead, redact: func(s string) string { return redact.Text(s, hide) }}
	var a Agent
	var s *live
	if named := o.File.NamedAgent(o.Agent.Name); named == nil {
		err = fmt.Errorf("agent.name: no named agent is called %s", o.Agent.Name)
	} else {
		s, err = a.startNamed(ctx, u, named, -1)
	}
	if err != nil {
		return nil, err
	}
	return &Outside{s: s, hide: hide, span: span}, nil
}

// Prompt runs one turn.
func (o *Outside) Prompt(ctx context.Context, text string) (harness.Turn, error) {
	return o.s.Prompt(ctx, text)
}

// Close ends the session.
func (o *Outside) Close() error { return o.s.Close() }

// Kill ends the session at once.
func (o *Outside) Kill() error { return o.s.Kill() }

// Hide replaces the values of the variables the file's steps take as
// {{ env.<NAME> }}, and those the session's MCP servers are given, with
// [env.<NAME>], as a step's log does.
func (o *Outside) Hide(text string) string { return o.hide(text) }

// HideSpan is the length of the longest text Hide replaces, 0 when it
// replaces none: a text cut anywhere holds at most that much of a value
// Hide no longer recognises.
func (o *Outside) HideSpan() int { return o.span }

// SecretEnv is the values the file's steps take as {{ env.<NAME> }}, by
// name, of those set in looprail's environment: what Hide hides, for a
// process of looprail's own, such as the operator's tool server, to hide
// too.
func SecretEnv(f *spec.File) map[string]string {
	out := map[string]string{}
	if f == nil {
		return out
	}
	for _, s := range f.Steps {
		for _, n := range s.EnvRefs {
			if v, ok := os.LookupEnv(n); ok {
				out[n] = v
			}
		}
	}
	return out
}

// HideEnv hides the values of the variables names from looprail's
// environment, with [env.<NAME>], as Hide does. A name not set hides
// nothing.
func HideEnv(names []string) func(string) string {
	hide, _ := hideEnv(names)
	return hide
}

// hideEnv is HideEnv, with the length of the longest text it replaces.
func hideEnv(names []string) (func(string) string, int) {
	var set []string
	for _, n := range names {
		if _, ok := os.LookupEnv(n); ok {
			set = append(set, n)
		}
	}
	sec, err := lookupSecrets(set)
	if err != nil || len(set) == 0 {
		return func(s string) string { return s }, 0
	}
	return sec.Hide, sec.longest
}

func fileSecrets(f *spec.File, servers []harness.MCPServer) (func(string) string, int) {
	names := slices.Collect(maps.Keys(SecretEnv(f)))
	for _, m := range servers {
		names = slices.AppendSeq(names, maps.Keys(m.Env))
	}
	return hideEnv(names)
}
