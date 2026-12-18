package harness

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	acp "github.com/coder/acp-go-sdk"
)

// authRequiredCode is ACP's auth_required error.
const authRequiredCode = -32000

// AuthRequiredError is a harness that refused session/new or a prompt
// because it is not signed in: ACP's auth_required, or an error whose text
// says authentication is required.
type AuthRequiredError struct {
	Err error
}

func (e *AuthRequiredError) Error() string { return e.Err.Error() }

func (e *AuthRequiredError) Unwrap() error { return e.Err }

// IsAuthRequired says err is a harness's refusal for want of a sign-in.
func IsAuthRequired(err error) bool {
	var ae *AuthRequiredError
	return errors.As(err, &ae)
}

// authRequired wraps err in an AuthRequiredError when it is a refusal for
// want of a sign-in, and returns it as it is otherwise.
func authRequired(err error) error {
	if err == nil || IsAuthRequired(err) {
		return err
	}
	var re *acp.RequestError
	if errors.As(err, &re) && re.Code == authRequiredCode && !isLimitError(err) {
		return &AuthRequiredError{Err: err}
	}
	if strings.Contains(strings.ToLower(err.Error()), "authentication required") {
		return &AuthRequiredError{Err: err}
	}
	return err
}

// AuthMethod is one way a harness offers to sign in, as initialize
// advertises it: of type agent, where authenticate signs in, or terminal,
// where the client runs the harness's own command with Args and Env.
// Methods of type env_var, which would have looprail hold a key, are left
// out.
type AuthMethod struct {
	ID          string
	Name        string
	Description string
	Type        string
	Args        []string
	Env         map[string]string
}

// The types of an AuthMethod.
const (
	AuthAgent    = "agent"
	AuthTerminal = "terminal"
)

func authMethods(in []acp.AuthMethod) []AuthMethod {
	var out []AuthMethod
	for _, m := range in {
		switch {
		case m.Agent != nil:
			out = append(out, AuthMethod{ID: m.Agent.Id, Name: m.Agent.Name, Description: orEmpty(m.Agent.Description), Type: AuthAgent})
		case m.Terminal != nil:
			env := map[string]string{}
			for k, v := range m.Terminal.Env {
				env[k] = fmt.Sprint(v)
			}
			out = append(out, AuthMethod{ID: m.Terminal.Id, Name: m.Terminal.Name, Description: orEmpty(m.Terminal.Description), Type: AuthTerminal, Args: slices.Clone(m.Terminal.Args), Env: env})
		}
	}
	return out
}

func orEmpty(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// TerminalArgv is the command a terminal method runs: the harness's first
// word with the method's arguments.
func (m AuthMethod) TerminalArgv(command []string) []string {
	if len(command) == 0 {
		return nil
	}
	return append([]string{command[0]}, m.Args...)
}

// TerminalEnv is env with the method's variables on top.
func (m AuthMethod) TerminalEnv(env []string) []string {
	return MergeEnv(env, maps.Clone(m.Env))
}

// Authenticate signs in with the method id, on a session Spec.AuthOnly
// started. An agent method may open a browser and wait for it, so it ends
// with ctx.
func (s *Session) Authenticate(ctx context.Context, id string) error {
	_, err := call(ctx, s, "authenticate", func(ctx context.Context) (acp.AuthenticateResponse, error) {
		return s.conn.Authenticate(ctx, acp.AuthenticateRequest{MethodId: id})
	})
	return err
}

// Logout signs the harness out, when it advertised logout.
func (s *Session) Logout(ctx context.Context) error {
	if !s.CanLogout {
		return errors.New("the harness offers no logout")
	}
	_, err := call(ctx, s, "logout", func(ctx context.Context) (acp.LogoutResponse, error) {
		return s.conn.Logout(ctx, acp.LogoutRequest{})
	})
	return err
}

// CheckSession opens a session with no MCP servers, to see whether the
// harness takes one: nil when it does, an AuthRequiredError when it wants a
// sign-in. The session is left to the harness, which ends it as it closes.
func (s *Session) CheckSession(ctx context.Context) error {
	cwd, err := filepath.Abs(s.spec.Cwd)
	if err != nil {
		return err
	}
	_, err = call(ctx, s, "session/new", func(ctx context.Context) (acp.NewSessionResponse, error) {
		return s.conn.NewSession(ctx, acp.NewSessionRequest{Cwd: cwd, McpServers: []acp.McpServer{}})
	})
	return authRequired(err)
}
