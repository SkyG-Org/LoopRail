package operator

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/fsx"
)

const commandsDir = "commands"

// The states of a command the operator asked a person to run.
const (
	// CommandAsked waits for a person's answer, and CommandRunning runs.
	CommandAsked   = "asked"
	CommandRunning = "running"
	// CommandRan ran to its end or was killed, as Exit and Error say.
	CommandRan = "ran"
	// CommandDeclined is one a person declined, which ran nothing.
	CommandDeclined = "declined"
	// CommandClosed is one whose question closed with no answer, as when
	// the run ended, or that no one could be asked: it ran nothing.
	CommandClosed = "closed"
)

// Command is a command the operator asked a person to run, as
// commands/<n>.json holds it: what it asked, and what came of it. The tool
// server writes it asked; the run's process writes the rest.
type Command struct {
	N       int       `json:"n"`
	Turn    int       `json:"turn"`
	Command string    `json:"command"`
	Cwd     string    `json:"cwd"`
	Why     string    `json:"why"`
	Asked   time.Time `json:"asked"`
	State   string    `json:"state"`
	// Ran is the command that ran: the person's own for run_edited.
	Ran    string `json:"ran,omitempty"`
	Edited bool   `json:"edited,omitempty"`
	// Exit is its exit code, nil when it did not exit by itself, and Error
	// what kept it from running or ended it.
	Exit  *int   `json:"exit,omitempty"`
	Error string `json:"error,omitempty"`
	// Closed says why a closed one ran nothing.
	Closed string     `json:"closed,omitempty"`
	Ended  *time.Time `json:"ended,omitempty"`
	// Bytes is the size of its output, before Cut cut it.
	Bytes int64 `json:"bytes,omitempty"`
	Cut   bool  `json:"cut,omitempty"`
}

// Done says the command reached its end: it ran, or never will.
func (c Command) Done() bool {
	return c.State == CommandRan || c.State == CommandDeclined || c.State == CommandClosed
}

// Outcome is one line on what came of the command.
func (c Command) Outcome() string {
	switch c.State {
	case CommandAsked:
		return "waiting for a person's answer"
	case CommandRunning:
		return "running"
	case CommandDeclined:
		return "a person declined it; nothing ran"
	case CommandClosed:
		return "nothing ran: " + c.Closed
	}
	what := "ran"
	if c.Edited {
		what = "ran as a person edited it"
	}
	switch {
	case c.Exit != nil && c.Error != "":
		return fmt.Sprintf("%s, exit %d: %s", what, *c.Exit, c.Error)
	case c.Exit != nil:
		return fmt.Sprintf("%s, exit %d", what, *c.Exit)
	}
	return what + ": " + c.Error
}

func (c Command) hidden(hide func(string) string) Command {
	ref := func(s string) string { return hiddenSecret.ReplaceAllString(hide(s), "$${$1}") }
	c.Command, c.Ran = ref(c.Command), ref(c.Ran)
	c.Cwd, c.Why, c.Error, c.Closed = hide(c.Cwd), hide(c.Why), hide(c.Error), hide(c.Closed)
	return c
}

// CommandPath is the path of commands/<n>.json.
func (f *Folder) CommandPath(n int) string {
	return filepath.Join(f.root, commandsDir, strconv.Itoa(n)+".json")
}

// CommandOutputPath is the path of commands/<n>.log, the output of command
// n, its secrets hidden.
func (f *Folder) CommandOutputPath(n int) string {
	return filepath.Join(f.root, commandsDir, strconv.Itoa(n)+".log")
}

// WriteCommand writes c, asked, to the next commands/<n>.json, numbered
// from 1, and returns it with its number. Its secrets are hidden, and in
// its command a hidden secret becomes ${<NAME>}, as in a fix step, so it
// reads the secret from the environment it runs in.
func (f *Folder) WriteCommand(c Command) (Command, error) {
	if strings.TrimSpace(c.Command) == "" {
		return c, errors.New("a command to run is needed")
	}
	dir, err := f.mkdir(commandsDir)
	if err != nil {
		return c, err
	}
	n, err := allocate(dir, numbered{suffix: ".json"}, func(path string) error {
		file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err != nil {
			return err
		}
		return file.Close()
	})
	if err != nil {
		return c, fmt.Errorf("command: %w", err)
	}
	c.N, c.State = n, CommandAsked
	if c.Asked.IsZero() {
		c.Asked = time.Now().UTC()
	}
	return c.hidden(f.hidden), f.UpdateCommand(c)
}

// UpdateCommand replaces commands/<n>.json with c, its secrets hidden.
func (f *Folder) UpdateCommand(c Command) error {
	b, err := json.MarshalIndent(c.hidden(f.hidden), "", "  ")
	if err != nil {
		return err
	}
	return fsx.Replace(f.CommandPath(c.N), append(b, '\n'), fsx.Options{})
}

// ReadCommand reads commands/<n>.json.
func (f *Folder) ReadCommand(n int) (Command, error) {
	var c Command
	b, err := os.ReadFile(f.CommandPath(n))
	if err != nil {
		return c, fmt.Errorf("no command %d was asked: %w", n, err)
	}
	if err := json.Unmarshal(b, &c); err != nil {
		return c, fmt.Errorf("command %d: %w", n, err)
	}
	return c, nil
}

// WriteCommandOutput writes the output of command n, its secrets already
// hidden, to commands/<n>.log.
func (f *Folder) WriteCommandOutput(n int, text string) error {
	return fsx.Replace(f.CommandOutputPath(n), []byte(text), fsx.Options{})
}
