package kinds

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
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
	ln  net.Listener
	dir string
	b   *binding
	wg  sync.WaitGroup

	mu     sync.Mutex
	conns  map[net.Conn]bool
	closed bool
}

// startStateBridge listens on a socket of its own in a new folder under the
// temp folder, whose path stays short enough for a socket.
func startStateBridge(b *binding) (*stateBridge, error) {
	dir, err := os.MkdirTemp("", "lrs-")
	if err != nil {
		return nil, err
	}
	ln, err := net.Listen("unix", filepath.Join(dir, "s"))
	if err != nil {
		os.RemoveAll(dir)
		return nil, err
	}
	sb := &stateBridge{ln: ln, dir: dir, b: b, conns: map[net.Conn]bool{}}
	sb.wg.Add(1)
	go sb.accept()
	return sb, nil
}

func (sb *stateBridge) socket() string { return sb.ln.Addr().String() }

// server is the MCP server the harness starts for the session: looprail
// itself, by self, serving StateToolsCommand on the bridge's socket.
func (sb *stateBridge) server(self []string) harness.MCPServer {
	args := append(append([]string{}, self[1:]...), StateToolsCommand, sb.socket())
	return harness.MCPServer{Name: StateToolsServerName, Command: self[0], Args: args}
}

func (sb *stateBridge) accept() {
	defer sb.wg.Done()
	for {
		conn, err := sb.ln.Accept()
		if err != nil {
			return
		}
		sb.mu.Lock()
		if sb.closed {
			sb.mu.Unlock()
			conn.Close()
			return
		}
		sb.conns[conn] = true
		sb.mu.Unlock()
		sb.wg.Add(1)
		go func() {
			defer sb.wg.Done()
			sb.serve(conn)
			sb.mu.Lock()
			delete(sb.conns, conn)
			sb.mu.Unlock()
		}()
	}
}

func (sb *stateBridge) serve(conn net.Conn) {
	defer conn.Close()
	sc := bufio.NewScanner(conn)
	sc.Buffer(nil, 16<<20)
	enc := json.NewEncoder(conn)
	for sc.Scan() {
		var req stateRequest
		reply := stateReply{}
		if err := json.Unmarshal(sc.Bytes(), &req); err != nil {
			reply.Error = err.Error()
		} else {
			reply = sb.answer(req)
		}
		if err := enc.Encode(reply); err != nil {
			return
		}
	}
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
			return stateReply{Error: fmt.Sprintf("state %s is not declared; the looprail declares %s", req.Name, declaredNames(st.Declared()))}
		}
		return stateReply{Value: v}
	}
	value, err := decodeJSON(string(req.Value))
	if err != nil {
		return stateReply{Error: fmt.Sprintf("the value is not JSON: %v", err)}
	}
	switch req.Op {
	case spec.StateSet:
		err = st.Set(req.Name, value)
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

func declaredNames(decls []spec.StateValue) string {
	if len(decls) == 0 {
		return "none"
	}
	names := make([]string, len(decls))
	for i, d := range decls {
		names[i] = d.Name
	}
	return strings.Join(names, ", ")
}

// close stops listening, drops the connections a tool server that
// outlived its session still holds, waits for the calls in flight and
// removes the socket's folder.
func (sb *stateBridge) close() {
	sb.ln.Close()
	sb.mu.Lock()
	sb.closed = true
	for conn := range sb.conns {
		conn.Close()
	}
	sb.mu.Unlock()
	sb.wg.Wait()
	os.RemoveAll(sb.dir)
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
	sc := bufio.NewScanner(conn)
	sc.Buffer(nil, 16<<20)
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
	Value any    `json:"value" jsonschema:"The new value, as the entry's JSON Schema allows: a string, a whole number, a number, true or false, an array or an object."`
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
