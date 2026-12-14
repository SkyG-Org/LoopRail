package harness

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
)

// RepeatLimit is how many times in a row an agent may make the same tool
// call and get the same error before its turn ends. A small model can send
// one failing call again for as long as its harness lets the turn go on, and
// is never idle while it does.
const RepeatLimit = 10

// RepeatError ends a turn whose agent made the same tool call, with the same
// arguments, and got the same error RepeatLimit times in a row. Tool is the
// tool's own name, without its MCP server's prefix.
type RepeatError struct {
	Tool    string
	Message string
	Times   int
}

func (e *RepeatError) Error() string {
	return fmt.Sprintf("the agent repeated a failing call to %s %d times: %s", e.Tool, e.Times, cmp.Or(e.Message, "it returned no error text"))
}

// Repeats counts how many times in a row the same call failed the same way.
// Its zero value has counted nothing.
type Repeats struct {
	key   string
	times int
}

// Answered records the end of a call to tool, with args, that failed with
// msg, or succeeded when msg is "". It returns the RepeatError that ends the
// turn once the same call failed the same way RepeatLimit times in a row,
// and then counts from 0 again; else nil. Any other call or result starts
// the count again.
func (r *Repeats) Answered(tool, args, msg string) *RepeatError {
	if msg == "" {
		r.Reset()
		return nil
	}
	key, _ := json.Marshal([]string{tool, args, msg})
	if string(key) != r.key {
		*r = Repeats{key: string(key)}
	}
	r.times++
	if r.times < RepeatLimit {
		return nil
	}
	*r = Repeats{}
	return &RepeatError{Tool: tool, Message: msg, Times: RepeatLimit}
}

// Reset starts the count again.
func (r *Repeats) Reset() { *r = Repeats{} }

// repeated records the end of a call as the harness shows it, and returns
// the RepeatError that ends the turn once the same call failed with the same
// error RepeatLimit times in a row, else nil. A call of a server of
// Spec.Reports is counted by Answered alone, so it is not counted here, and
// starts nothing again. A call whose arguments the harness did not send, or
// sent empty, as codex does for an MCP tool's, is never the same call: its
// arguments cannot be told apart. c.mu must be held.
func (c *client) repeated(tc *toolCall, e ToolEvent) *RepeatError {
	server, tool := tc.shape.mcpTool(c.servers)
	if server != "" && slices.Contains(c.reports, server) {
		return nil
	}
	args, _ := json.Marshal(tc.rawInput)
	if e.State != ToolFailed || noArgs(string(args)) {
		c.failing.Reset()
		return nil
	}
	return c.failing.Answered(cmp.Or(tool, tc.name, e.Title), e.Title+"\n"+string(args), e.Error)
}

// noArgs says the JSON of a call's raw input holds no arguments.
func noArgs(args string) bool {
	switch args {
	case "", "null", "{}", "[]", `""`:
		return true
	}
	return false
}

// Answered records the end of a call to tool, one of a server of
// Spec.Reports, with args, that failed with msg, or succeeded when msg is
// "", on the same count as the calls the harness shows. Once the same call
// failed the same way RepeatLimit times in a row, it ends the turn in
// progress with a RepeatError, which Prompt then returns. It records nothing
// between turns.
func (s *Session) Answered(tool, args, msg string) { s.client.answered(tool, args, msg) }

func (c *client) answered(tool, args, msg string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.refuse == nil {
		return
	}
	if err := c.failing.Answered(tool, args, msg); err != nil {
		c.logf("looprail: %v, so the turn ends\n", err)
		c.refuse(err)
	}
}

// serverNames is the names of servers.
func serverNames(servers []MCPServer) []string {
	names := make([]string, len(servers))
	for i, s := range servers {
		names[i] = s.Name
	}
	return names
}
