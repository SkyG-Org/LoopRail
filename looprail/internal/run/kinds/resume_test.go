package kinds

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/agent/acptest"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
)

type memSessions struct {
	mu   sync.Mutex
	recs map[string]engine.SessionRecord
}

func (m *memSessions) Save(recs map[string]engine.SessionRecord) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.recs = maps.Clone(recs)
	return nil
}

const twoCoderSteps = `
[[step.code]]
kind = "agent"
description = "Runs code."
cwd = %[1]q
agent = { name = "coder" }
brief = "brief.md"

[step.code.outputs]
message = { description = "The message.", schema = { type = "string" } }

[[step.next]]
kind = "agent"
description = "Runs next."
cwd = %[1]q
needs = ["code"]
agent = { name = "coder" }
brief = "brief.md"

[step.next.outputs]
message = { description = "The message.", schema = { type = "string" } }
`

// TestAContinuedRunLoadsItsAgentsSession runs a "run" agent's two steps, then
// continues the run as if its process died in the second: the second step
// loads the first run's session, or says why it could not.
func TestAContinuedRunLoadsItsAgentsSession(t *testing.T) {
	dir, runDir := t.TempDir(), t.TempDir()
	sessions := filepath.Join(dir, "sessions")
	text := fmt.Sprintf(coder, "run") + fmt.Sprintf(twoCoderSteps, dir)
	reply := []string{"-reply", `{"message":"ok"}`}
	first := &memSessions{}
	runWith := func(flags []string, configure func(*engine.Engine)) sessionRun {
		t.Helper()
		log := filepath.Join(t.TempDir(), "calls")
		pool := engine.NewPool()
		defer pool.Close()
		r := runEngine(t, Runners(), text, map[string][]string{"CODE": append([]string{"-log", log}, flags...)}, nil, func(e *engine.Engine) {
			e.RunDir, e.Pool = runDir, pool
			configure(e)
		})
		return sessionRun{agentRun: r, calls: acptest.Calls(t, log)}
	}
	r := runWith(append([]string{"-sessions", sessions}, reply...), func(e *engine.Engine) { e.Pool.Persist(first, nil, false) })
	rec, ok := first.recs["run/coder"]
	if r.code != 0 || !ok || rec.Agent != "coder" || rec.Cwd != dir {
		t.Fatalf("exit %d, records %+v\n%s", r.code, first.recs, r.output)
	}
	for _, c := range []struct {
		name   string
		flags  []string
		calls  []string
		prompt string
		event  string
	}{
		{name: "loaded", flags: []string{"-sessions", sessions}, calls: []string{"session/load " + rec.ID, "session/prompt"},
			prompt: "This is the same session"},
		{name: "not offered", calls: []string{"session/new", "session/prompt"},
			prompt: "could not be continued, so this is a new one: you have no context from the steps before this one in this run, nor from the first attempt at this one",
			event:  "a new coder session: its session from before the run stopped could not be continued (the harness does not offer session/load), so the agent has no context from the steps before"},
	} {
		t.Run(c.name, func(t *testing.T) {
			again := &memSessions{}
			r := runWith(append(c.flags, reply...), func(e *engine.Engine) {
				e.Pool.Persist(again, first.recs, true)
				e.Resume = &engine.Checkpoint{Steps: map[string]*engine.StepCheckpoint{
					"code": {Status: engine.Passed, Loops: 1, Outputs: map[string]any{"message": "ok"}},
					"next": {Status: engine.Pending, Loops: 1, Active: true},
				}}
			})
			if st := r.st.get("next"); r.code != 0 || st.Status != engine.Passed || st.Session != c.event {
				t.Fatalf("exit %d, next %+v\n%s", r.code, st, r.output)
			}
			if !slices.Equal(r.calls, c.calls) {
				t.Errorf("calls %q, want %q", r.calls, c.calls)
			}
			if len(r.prompts) != 1 || !strings.Contains(r.prompts[0], interruptedMarker+" at ") || !strings.Contains(r.prompts[0], c.prompt) {
				t.Errorf("the prompt:\n%s", strings.Join(r.prompts, acptest.PromptSeparator))
			}
			if got := again.recs["run/coder"].ID; (got == rec.ID) != (c.event == "") {
				t.Errorf("the run folder keeps session %s; the first run's was %s", got, rec.ID)
			}
		})
	}
}
