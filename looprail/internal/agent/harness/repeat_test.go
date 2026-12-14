package harness

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"

	acp "github.com/coder/acp-go-sdk"
)

// A turn ends once the agent makes the same failing call, with the same
// arguments and the same error, RepeatLimit times in a row, and not before.
// Any other call or result starts the count again.
func TestATurnEndsOnTheTenthSameFailingCallInARow(t *testing.T) {
	const stateErr = `state approved is true or false: "yes" is not true or false`
	setYes := map[string]any{"name": "approved", "value": "yes"}
	type end struct {
		input  map[string]any
		status acp.ToolCallStatus
		err    string
	}
	same := end{setYes, acp.ToolCallStatusFailed, stateErr}
	times := func(n int, e end) []end {
		out := make([]end, n)
		for i := range out {
			out[i] = e
		}
		return out
	}
	join := func(parts ...[]end) []end {
		var out []end
		for _, p := range parts {
			out = append(out, p...)
		}
		return out
	}
	for _, tc := range []struct {
		name  string
		calls []end
		ends  bool
	}{
		{"nine", times(9, same), false},
		{"ten", times(10, same), true},
		{"other arguments between", join(times(9, same), []end{{map[string]any{"name": "approved", "value": "no"}, acp.ToolCallStatusFailed, `state approved is true or false: "no" is not true or false`}}, times(9, same)), false},
		{"a success between", join(times(9, same), []end{{map[string]any{"name": "approved", "value": true}, acp.ToolCallStatusCompleted, ""}}, times(9, same)), false},
		{"another error between", join(times(9, same), []end{{setYes, acp.ToolCallStatusFailed, "the run is gone"}}, times(9, same)), false},
		// A harness that sends no arguments, or empty ones, leaves calls with
		// other arguments that fail the same way indistinguishable.
		{"no arguments", times(10, end{nil, acp.ToolCallStatusFailed, stateErr}), false},
		{"empty arguments", times(10, end{map[string]any{}, acp.ToolCallStatusFailed, stateErr}), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var ended []error
			c := &client{}
			c.begin("s", func(err error) { ended = append(ended, err) })
			for i, call := range tc.calls {
				id := acp.ToolCallId(fmt.Sprint(i))
				c.toolEvent(acp.SessionUpdate{ToolCall: &acp.SessionUpdateToolCall{ToolCallId: id, Title: "state_set", Status: acp.ToolCallStatusPending, RawInput: call.input}})
				status := call.status
				var content []acp.ToolCallContent
				if call.err != "" {
					content = []acp.ToolCallContent{acp.ToolContent(acp.TextBlock(call.err))}
				}
				c.toolEvent(acp.SessionUpdate{ToolCallUpdate: &acp.SessionToolCallUpdate{ToolCallId: id, Status: &status, Content: content}})
			}
			if !tc.ends {
				if len(ended) != 0 {
					t.Fatalf("the turn ended with %v", ended)
				}
				return
			}
			want := "the agent repeated a failing call to state_set 10 times: " + stateErr
			if len(ended) != 1 || ended[0].Error() != want {
				t.Fatalf("the turn ended with %v, want once with %q", ended, want)
			}
		})
	}
}

// A call of a server that reports its own calls is counted from its reports
// alone, in each form a harness shows one: the harness's own failed call
// neither counts again nor starts the count again, so the tenth report ends
// the turn. A failing call of another MCP server is counted as the harness
// shows it. Both name the tool by its own name, without the server's prefix.
func TestTheCallsOfAServerThatReportsAreCountedFromItsReportsAlone(t *testing.T) {
	const (
		stateErr = `state approved is true or false: "yes" is not true or false`
		input    = `{"name":"approved","value":"yes"}`
		failed   = `{"sessionUpdate":"tool_call_update","toolCallId":"%s","status":"failed","content":[{"type":"content","content":{"type":"text","text":"` + `state approved is true or false: \"yes\" is not true or false` + `"}}]}`
	)
	for _, tc := range []struct {
		name  string
		shows []string
	}{
		{"claude names the tool", []string{`{"sessionUpdate":"tool_call","toolCallId":"%s","title":"mcp__looprail-state__state_set","kind":"other","status":"pending","rawInput":` + input + `,"_meta":{"claudeCode":{"toolName":"mcp__looprail-state__state_set"}}}`}},
		{"claude titles the tool", []string{`{"sessionUpdate":"tool_call","toolCallId":"%s","title":"mcp__looprail-state__state_set","kind":"other","status":"pending","rawInput":` + input + `}`}},
		{"claude names the server", []string{`{"sessionUpdate":"tool_call","toolCallId":"%s","title":"state_set","kind":"other","status":"pending","rawInput":` + input + `,"_meta":{"claudeCode":{"mcpServer":{"name":"looprail-state","source":"config"}}}}`}},
		{"codex", []string{`{"sessionUpdate":"tool_call","toolCallId":"%s","title":"mcp.looprail-state.state_set","kind":"execute","status":"in_progress","rawInput":` + input + `,"_meta":{"is_mcp_tool_call":true}}`}},
		{"grok", []string{
			`{"sessionUpdate":"tool_call","toolCallId":"%s","title":"use_tool","rawInput":{},"_meta":{"x.ai/tool":{"version":1,"name":"use_tool","kind":"use_tool","read_only":false}}}`,
			`{"sessionUpdate":"tool_call_update","toolCallId":"%s","kind":"other","title":"looprail-state__state_set","rawInput":{"variant":"UseTool","tool_name":"looprail-state__state_set","tool_input":` + input + `}}`,
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var ended []error
			c := &client{servers: []string{"looprail-state"}, reports: []string{"looprail-state"}}
			c.begin("s", func(err error) { ended = append(ended, err) })
			for i := range RepeatLimit {
				c.answered("state_set", input, stateErr)
				id := fmt.Sprint(i)
				for _, show := range append(slices.Clone(tc.shows), failed) {
					var u acp.SessionUpdate
					if err := json.Unmarshal([]byte(fmt.Sprintf(show, id)), &u); err != nil {
						t.Fatal(err)
					}
					c.toolEvent(u)
				}
			}
			want := "the agent repeated a failing call to state_set 10 times: " + stateErr
			if len(ended) != 1 || ended[0].Error() != want {
				t.Fatalf("the turn ended with %v, want once with %q", ended, want)
			}
		})
	}
	t.Run("another server", func(t *testing.T) {
		var ended []error
		c := &client{servers: []string{"looprail-state", "files"}, reports: []string{"looprail-state"}}
		c.begin("s", func(err error) { ended = append(ended, err) })
		for i := range RepeatLimit {
			id := acp.ToolCallId(fmt.Sprint(i))
			c.toolEvent(acp.SessionUpdate{ToolCall: &acp.SessionUpdateToolCall{ToolCallId: id, Title: "mcp__files__read", Kind: acp.ToolKindOther, Status: acp.ToolCallStatusPending, RawInput: map[string]any{"path": "a"}}})
			status := acp.ToolCallStatusFailed
			c.toolEvent(acp.SessionUpdate{ToolCallUpdate: &acp.SessionToolCallUpdate{ToolCallId: id, Status: &status, Content: []acp.ToolCallContent{acp.ToolContent(acp.TextBlock("no such file"))}}})
		}
		want := "the agent repeated a failing call to read 10 times: no such file"
		if len(ended) != 1 || ended[0].Error() != want {
			t.Fatalf("the turn ended with %v, want once with %q", ended, want)
		}
	})
}
