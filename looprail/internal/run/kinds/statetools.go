package kinds

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"slices"
	"sync"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/SkyG-Org/Looprail/looprail/internal/agent/harness"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// StateToolsCommand is the hidden looprail command that serves an agent
// step's state tools over MCP on stdio, for its harness. It knows the run
// only through the socket it is given, which the run's process listens on
// for the session.
const StateToolsCommand = "state-tools"

// StateToolsServerName is the name the state tools' server goes by in the
// agent's session.
const StateToolsServerName = "looprail-state"

// The state tools of LRP-0029.
const (
	StateGetTool    = "state_get"
	StateSetTool    = "state_set"
	StateAppendTool = "state_append"
)

// stateRequest is one call of a state tool, as the tool server passes it
// to the run, and stateReply the run's answer: the value the entry holds
// after it, or the rule it broke.
type stateRequest struct {
	Op    string          `json:"op"`
	Name  string          `json:"name,omitempty"`
	Value json.RawMessage `json:"value,omitempty"`
}

type stateReply struct {
	Value any    `json:"value,omitempty"`
	Error string `json:"error,omitempty"`
}

const stateGet = "get"

// stateBridge listens, for one session, for the calls its state tool
// server passes on, and answers each from the unit the session is bound to.
type stateBridge struct {
	*socketBridge
	b *binding
	// mu guards answered, which hears the end of each state call, as
	// harness.Session.Answered does, nil when nothing does.
	mu       sync.Mutex
	answered func(tool, args, msg string)
}

// startStateBridge listens on a socket of its own, as listenBridge says.
func startStateBridge(b *binding) (*stateBridge, error) {
	sb := &stateBridge{b: b}
	var err error
	if sb.socketBridge, err = listenBridge("lrs-", sb.serve); err != nil {
		return nil, err
	}
	return sb, nil
}

// server is the MCP server the harness starts for the session: looprail
// itself, by self, serving StateToolsCommand on the bridge's socket.
func (sb *stateBridge) server(self []string) harness.MCPServer {
	return harness.SelfServer(StateToolsServerName, self, StateToolsCommand, sb.socket())
}

func (sb *stateBridge) serve(conn net.Conn) {
	defer conn.Close()
	sc := newPipeScanner(conn)
	enc := json.NewEncoder(conn)
	for sc.Scan() {
		var req stateRequest
		reply := stateReply{}
		if err := json.Unmarshal(sc.Bytes(), &req); err != nil {
			reply.Error = err.Error()
		} else {
			reply = sb.answer(req)
		}
		sb.report(req, reply)
		if err := enc.Encode(reply); err != nil {
			return
		}
	}
}

// reporting sets what hears the end of each state call: the session's
// harness.Session.Answered, which counts the same failing call made again
// on the one count of the session's calls.
func (sb *stateBridge) reporting(answered func(tool, args, msg string)) {
	sb.mu.Lock()
	defer sb.mu.Unlock()
	sb.answered = answered
}

// report passes on the end of a state call, with its error, to what
// reporting set. The bridge sees every state call's error itself, also when
// the harness shows the failed call as completed, or sends no arguments for
// it.
func (sb *stateBridge) report(req stateRequest, reply stateReply) {
	sb.mu.Lock()
	answered := sb.answered
	sb.mu.Unlock()
	if answered != nil {
		answered(stateToolName(req.Op), req.Name+"\n"+string(req.Value), reply.Error)
	}
}

// stateToolName is the state tool that sends op.
func stateToolName(op string) string {
	switch op {
	case stateGet:
		return StateGetTool
	case spec.StateSet:
		return StateSetTool
	case spec.StateAppend:
		return StateAppendTool
	}
	return op
}

func (sb *stateBridge) answer(req stateRequest) stateReply {
	u := sb.b.unit()
	if u == nil || u.t.State == nil {
		return stateReply{Error: "no step of this session is running, so it has no state to read or change"}
	}
	st := u.t.State
	if req.Op == stateGet {
		if req.Name == "" {
			return stateReply{Value: st.All()}
		}
		v, ok := st.Get(req.Name)
		if !ok {
			return stateReply{Error: u.t.File.UndeclaredState(req.Name).Error()}
		}
		return stateReply{Value: v}
	}
	value, err := decodeJSON(string(req.Value))
	if err != nil {
		return stateReply{Error: fmt.Sprintf("the value is not JSON: %v", err)}
	}
	switch req.Op {
	case spec.StateSet:
		cast, ok := castString(u.t.File.StateDecl(req.Name), value)
		if !ok || st.Set(req.Name, cast) != nil {
			err = st.Set(req.Name, value)
		}
	case spec.StateAppend:
		entries, ok := value.([]any)
		if !ok {
			return stateReply{Error: fmt.Sprintf("state %s: entries must be a list of the entries to append", req.Name)}
		}
		err = st.Append(req.Name, entries)
	default:
		err = fmt.Errorf("%q is not a state tool", req.Op)
	}
	if err != nil {
		return stateReply{Error: err.Error()}
	}
	v, _ := st.Get(req.Name)
	return stateReply{Value: v}
}

// castString reads value, a string state_set was given for an entry whose
// schema names only true or false and numbers, as the JSON it holds: "true"
// as true and "42" as 42, which a small model sends for a boolean or a
// number. ok is false for any other value, entry or text, and for text that
// holds no true, false or number; the set then checks the string as it came,
// and fails with the error that names the type.
func castString(d *spec.Declaration, value any) (any, bool) {
	text, ok := value.(string)
	if !ok || d == nil {
		return nil, false
	}
	types := d.Schema.Types()
	if len(types) == 0 || slices.ContainsFunc(types, func(t string) bool { return t != "boolean" && t != "integer" && t != "number" }) {
		return nil, false
	}
	v, err := decodeJSON(text)
	if err != nil {
		return nil, false
	}
	switch v.(type) {
	case bool, int64, float64:
		return v, true
	}
	return nil, false
}

// StateTools is the client side of the bridge: the state tools a
// StateToolsCommand serves, each passed on to the run over the socket.
type StateTools struct {
	mu   sync.Mutex
	conn net.Conn
	sc   *bufio.Scanner
}

// DialStateTools connects to the socket a run's session listens on.
func DialStateTools(socket string) (*StateTools, error) {
	conn, err := net.Dial("unix", socket)
	if err != nil {
		return nil, err
	}
	sc := newPipeScanner(conn)
	return &StateTools{conn: conn, sc: sc}, nil
}

func (s *StateTools) Close() error { return s.conn.Close() }

func (s *StateTools) call(req stateRequest) (any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	if _, err := s.conn.Write(append(b, '\n')); err != nil {
		return nil, fmt.Errorf("the run is gone: %w", err)
	}
	if !s.sc.Scan() {
		return nil, fmt.Errorf("the run is gone: %w", errors.Join(s.sc.Err(), io.ErrUnexpectedEOF))
	}
	var reply stateReply
	if err := json.Unmarshal(s.sc.Bytes(), &reply); err != nil {
		return nil, err
	}
	if reply.Error != "" {
		return nil, errors.New(reply.Error)
	}
	return reply.Value, nil
}

type stateGetIn struct {
	Name string `json:"name,omitempty" jsonschema:"The entry of the state to read; leave it out for the whole state."`
}

type stateSetIn struct {
	Name  string `json:"name" jsonschema:"The entry of the state to set."`
	Value any    `json:"value" jsonschema:"The new value, as the entry's JSON Schema allows: a string, a whole number, a number, true or false, an array or an object. Send true, false and numbers as JSON, without quotes."`
}

type stateAppendIn struct {
	Name    string `json:"name" jsonschema:"The entry of the state to append to, whose schema has type array."`
	Entries []any  `json:"entries" jsonschema:"The entries to add at the end of the array, each as the array's items schema allows."`
}

type stateOut struct {
	Value any `json:"value" jsonschema:"The value the entry, or the whole state, holds now."`
}

// Register adds the three state tools to m.
func (s *StateTools) Register(m *mcp.Server) {
	mcp.AddTool(m, &mcp.Tool{Name: StateGetTool, Description: "Read the run's state: one entry by name, or all of them. A step sees the state as it was when it started, with its own changes."},
		func(_ context.Context, _ *mcp.CallToolRequest, in stateGetIn) (*mcp.CallToolResult, stateOut, error) {
			v, err := s.call(stateRequest{Op: stateGet, Name: in.Name})
			return nil, stateOut{Value: v}, err
		})
	mcp.AddTool(m, &mcp.Tool{Name: StateSetTool, Description: "Set one entry of the run's state. The value is checked against the entry's JSON Schema; one that breaks it changes nothing, and the error names the keyword it breaks."},
		func(_ context.Context, _ *mcp.CallToolRequest, in stateSetIn) (*mcp.CallToolResult, stateOut, error) {
			raw, err := json.Marshal(in.Value)
			if err != nil {
				return nil, stateOut{}, err
			}
			v, err := s.call(stateRequest{Op: spec.StateSet, Name: in.Name, Value: raw})
			return nil, stateOut{Value: v}, err
		})
	mcp.AddTool(m, &mcp.Tool{Name: StateAppendTool, Description: "Append entries to an array of the run's state. The array it leaves is checked against the entry's whole JSON Schema, maxItems and uniqueItems among it; if it breaks them nothing is appended, and the error names the keyword."},
		func(_ context.Context, _ *mcp.CallToolRequest, in stateAppendIn) (*mcp.CallToolResult, stateOut, error) {
			raw, err := json.Marshal(in.Entries)
			if err != nil {
				return nil, stateOut{}, err
			}
			v, err := s.call(stateRequest{Op: spec.StateAppend, Name: in.Name, Value: raw})
			return nil, stateOut{Value: v}, err
		})
}
