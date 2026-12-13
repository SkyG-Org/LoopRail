package kinds

import (
	"os"
	"strings"
	"sync"

	"github.com/SkyG-Org/Looprail/looprail/bgtask"
	"github.com/SkyG-Org/Looprail/looprail/internal/agent/harness"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/text"
)

// agentLog writes what one unit's session does as records of the step
// run's log: its thinking, its messages, its tool calls and the files they
// touched, its background task updates and the harness's own output.
type agentLog struct {
	w *logs.Writer

	mu sync.Mutex
	// calls is the block of each tool call whose start was written.
	calls map[string]string
	// partial is the harness's output after its last full line.
	partial []byte
	closed  bool
}

func newAgentLog(w *logs.Writer) *agentLog {
	return &agentLog{w: w, calls: map[string]string{}}
}

func (l *agentLog) thought(s string) { l.w.Thought(s) }

func (l *agentLog) message(s string) { l.w.Message(s) }

// tool writes a call as it starts and its result as it ends, in one block,
// and returns the entry it wrote. A failed call's result carries its error
// text, its secrets hidden first and only then cut to logs.ErrorLimit, so
// no cut splits a secret and lets its start through. A call the agent
// announced already finished gets a block of its own.
func (l *agentLog) tool(e harness.ToolEvent) logs.Entry {
	l.mu.Lock()
	defer l.mu.Unlock()
	switch e.State {
	case harness.ToolStarted:
		call := logs.Entry{Source: logs.SourceAgent, Kind: logs.KindCall, Text: e.Title, Data: logs.AgentCallData{ID: e.ID, Name: e.Name}}
		block := l.w.Start(call)
		if e.ID != "" {
			l.calls[e.ID] = block
		}
		return call
	case harness.ToolEnded, harness.ToolFailed:
		r := logs.Entry{Source: logs.SourceAgent, Kind: logs.KindResult, Text: e.Line(), Data: logs.AgentResultData{ID: e.ID, Added: e.Added, Removed: e.Removed, Error: text.ClipHard(l.w.HideText(e.Error), logs.ErrorLimit)}}
		block, ok := l.calls[e.ID]
		if !ok {
			l.w.Start(r)
			return r
		}
		delete(l.calls, e.ID)
		r.Block = block
		l.w.Write(r)
		return r
	}
	return logs.Entry{}
}

// file writes a path a finished call read or wrote. The excerpt stays in
// the live line.
func (l *agentLog) file(e harness.FileEvent) {
	l.w.Write(logs.Entry{Source: logs.SourceAgent, Kind: logs.KindFile, Text: e.Path,
		Data: logs.FileData{Read: e.Access == harness.FileRead, Edited: e.Access == harness.FileEdited}})
}

// task writes a background task update.
func (l *agentLog) task(u bgtask.Update) {
	l.w.Write(logs.Entry{Source: logs.SourceAgent, Kind: logs.KindTask, Text: taskText(u), Data: logs.TaskData(u)})
}

// taskText is a task update's readable line: what the task is and its
// state, such as "async_task_state_update: go test (completed)".
func taskText(u bgtask.Update) string {
	what := u.Description
	if what == "" {
		what = u.Name
	}
	if what == "" {
		what = u.ID
	}
	line := u.Kind + ": " + what
	if u.State != "" {
		line += " (" + u.State + ")"
	}
	return line
}

// Write writes the harness's own output as stderr records, a line at a
// time. close writes what is left after the last line.
func (l *agentLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return len(p), nil
	}
	l.partial = append(l.partial, p...)
	for {
		i := strings.IndexByte(string(l.partial), '\n')
		if i < 0 {
			break
		}
		l.w.Stderr(strings.TrimSuffix(string(l.partial[:i]), "\r"))
		l.partial = l.partial[i+1:]
	}
	return len(p), nil
}

func (l *agentLog) close() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return
	}
	l.closed = true
	if len(l.partial) > 0 {
		l.w.Stderr(string(l.partial))
		l.partial = nil
	}
}

// hideSecrets makes w hide the values of the variables step s's session
// is given: those its templates reference, and those the MCP servers of
// the session name in their env.
func hideSecrets(w *logs.Writer, s *spec.Step, servers []harness.MCPServer) {
	if sec := stepSecrets(s, servers); sec != nil {
		w.Hide(sec.Hide)
	}
}

// stepSecrets holds the values of the variables step s is given, as
// hideSecrets says, and is nil when it has none.
func stepSecrets(s *spec.Step, servers []harness.MCPServer) *secrets {
	var names []string
	for _, n := range s.EnvRefs {
		if _, ok := os.LookupEnv(n); ok {
			names = append(names, n)
		}
	}
	for _, m := range servers {
		for n := range m.Env {
			if _, ok := os.LookupEnv(n); ok {
				names = append(names, n)
			}
		}
	}
	if len(names) == 0 {
		return nil
	}
	sec, err := lookupSecrets(names)
	if err != nil {
		return nil
	}
	return sec
}
