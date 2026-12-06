package optools

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator"
)

type requestCommandIn struct {
	Command string `json:"command" jsonschema:"The shell command to run, in full, as sh -c runs it. Reference a secret as ${NAME}, never its value."`
	Cwd     string `json:"cwd,omitempty" jsonschema:"The folder to run it in: absolute, or relative to the working folder; the working folder by default."`
	Why     string `json:"why" jsonschema:"Why it would help, in a sentence or two, for the person who decides."`
}

type commandResultIn struct {
	N    int `json:"n" jsonschema:"The command's number, as operator.request_command gave it."`
	From int `json:"from,omitempty" jsonschema:"The first line of its output, counted from 1; 1 by default."`
	Max  int `json:"max,omitempty" jsonschema:"The most lines to return: 200 by default, at most 500."`
}

// maxCommands is the most commands one turn asks a person to run.
const maxCommands = 3

func (s *Server) commandTools() []tool {
	return []tool{
		{"operator.request_command", typed(s.requestCommand),
			"Ask a person to run a shell command you cannot run yourself, with the folder to run it in and why. It returns at once: the run asks a person, and nothing runs unless they answer run, or run_edited with a command of their own. It runs with the run's environment. Its exit code comes in a later turn's prompt; read its output with operator.command_result. At most 3 a turn."},
		{"operator.command_result", typed(s.commandResult),
			"What came of a command you asked a person to run: waiting, declined, closed with no answer, or its exit code and its output, with secrets hidden, a page of lines at a time."},
	}
}

type commandOut struct {
	N    int    `json:"n"`
	Path string `json:"path"`
	Done string `json:"done"`
}

func (s *Server) requestCommand(_ context.Context, in requestCommandIn) (any, error) {
	if strings.TrimSpace(in.Command) == "" || strings.TrimSpace(in.Why) == "" {
		return nil, errors.New("give the command to run and why it would help")
	}
	cwd, err := s.commandDir(in.Cwd)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	t, j, entries, err := s.turnOf(Name("operator.request_command"), operator.TurnInvestigation, operator.TurnProposal, operator.TurnAnswer, operator.TurnStuckCheck)
	if err != nil {
		return nil, err
	}
	asked := 0
	for _, e := range entries {
		if e.Kind == operator.EntryCommandRequest {
			asked++
		}
	}
	if asked >= maxCommands {
		return nil, fmt.Errorf("turn %d already asked a person to run %d commands, the most a turn asks", t.N, maxCommands)
	}
	c, err := s.folder.WriteCommand(operator.Command{Turn: t.N, Command: in.Command, Cwd: cwd, Why: strings.TrimSpace(in.Why)})
	if err != nil {
		return nil, err
	}
	if err := j.Append(operator.Entry{Kind: operator.EntryCommandRequest, Command: &operator.CommandRequest{N: c.N}}); err != nil {
		return nil, err
	}
	return commandOut{N: c.N, Path: fmt.Sprintf("operator/commands/%d.json", c.N),
		Done: fmt.Sprintf("a person is asked to run command %d; nothing runs unless they agree, and nothing waits for them. "+
			"What came of it comes in a later turn's prompt, and %s with n = %d reads it", c.N, Name("operator.command_result"), c.N)}, nil
}

// commandDir is the folder a command runs in: dir, absolute or relative to
// the working folder, the working folder when empty, and the run folder
// for a run with none.
func (s *Server) commandDir(dir string) (string, error) {
	base := s.project
	if base == "" {
		base = s.runDir
	}
	if dir == "" {
		return base, nil
	}
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(base, dir)
	}
	info, err := os.Stat(dir)
	if err != nil {
		return "", fmt.Errorf("cwd: %w", err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("cwd %s is not a folder", dir)
	}
	return filepath.Clean(dir), nil
}

type commandResultOut struct {
	operator.Command
	Outcome string `json:"outcome"`
	Output  *Lines `json:"output,omitempty"`
}

func (s *Server) commandResult(_ context.Context, in commandResultIn) (any, error) {
	c, err := s.folder.ReadCommand(in.N)
	if err != nil {
		return nil, err
	}
	out := commandResultOut{Command: c, Outcome: c.Outcome()}
	if c.State != operator.CommandRan {
		return out, nil
	}
	b, err := os.ReadFile(s.folder.CommandOutputPath(in.N))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	page, err := pageLines(splitLines(string(b)), in.From, in.Max, Name("operator.command_result"))
	if err != nil {
		return nil, err
	}
	out.Output = &page
	return out, nil
}
