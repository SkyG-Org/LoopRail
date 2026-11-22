package kinds

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/SkyG-Org/LoopRail/looprail/internal/agent/harness"
	"github.com/SkyG-Org/LoopRail/looprail/internal/run/engine"
	"github.com/SkyG-Org/LoopRail/looprail/internal/spec"
)

// OutsideSpec is a session of an agent that is no step's, such as the run's
// operator: the agent, inline or named, started as a step's would be, with
// Servers as its only MCP servers. It is read-only but for the tools of
// those servers, so it needs an ACP harness: a row reached over HTTP or run
// in looprail's process cannot take MCP servers.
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
	// of the running turn's context. Either may be nil.
	OnTool    func(harness.ToolEvent)
	OnContext func(int)
	// Stderr receives the harness's own output. Nil drops it.
	Stderr io.Writer
}

// Outside is a started OutsideSpec.
type Outside struct {
	s    *live
	hide func(string) string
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
				o.OnContext(s.Context)
			}
		},
	}
	names := make([]string, len(o.Servers))
	for i, m := range o.Servers {
		names[i] = m.Name
	}
	u := unit{t: t, log: newAgentLog(nil), runDir: runDir, servers: o.Servers, readOnly: true, serverTools: names, needMCP: true, onTool: o.OnTool}
	var a Agent
	var s *live
	if o.Agent.Name == "" {
		s, err = a.startInline(ctx, u)
	} else if named := o.File.NamedAgent(o.Agent.Name); named == nil {
		err = fmt.Errorf("agent.name: no named agent is called %s", o.Agent.Name)
	} else {
		s, err = a.startNamed(ctx, u, named)
	}
	if err != nil {
		return nil, err
	}
	return &Outside{s: s, hide: fileSecrets(o.File, o.Servers)}, nil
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

func fileSecrets(f *spec.File, servers []harness.MCPServer) func(string) string {
	var names []string
	add := func(n string) {
		if _, ok := os.LookupEnv(n); ok {
			names = append(names, n)
		}
	}
	if f != nil {
		for _, s := range f.Steps {
			for _, n := range s.EnvRefs {
				add(n)
			}
		}
	}
	for _, m := range servers {
		for n := range m.Env {
			add(n)
		}
	}
	sec, err := lookupSecrets(names)
	if err != nil || len(names) == 0 {
		return func(s string) string { return s }
	}
	return sec.Hide
}
