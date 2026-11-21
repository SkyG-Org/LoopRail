package rundir

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"syscall"
	"time"
)

// ControlFile holds what a person asked of the process running a run from
// another process: Control writes it and signals that process, which takes
// it.
const ControlFile = "control.json"

// ControlSignal is the signal Control sends the process running the run,
// which then takes ControlFile.
const ControlSignal = syscall.SIGUSR1

// The actions a person may ask of a running run. Pause lets the units that
// run finish and starts no new one, resume starts them again, and kill ends
// the run at once, keeping its checkpoint.
const (
	ActionPause  = "pause"
	ActionResume = "resume"
	ActionKill   = "kill"
)

// Actions are the actions Control takes.
var Actions = []string{ActionPause, ActionResume, ActionKill}

type control struct {
	Action string    `json:"action"`
	At     time.Time `json:"at"`
}

// Control asks the process running the run in dir to take action: it
// writes ControlFile and sends that process ControlSignal, only while it
// holds RunLock, so a PID left behind is never signalled.
func Control(dir, action string) error {
	if !slices.Contains(Actions, action) {
		return fmt.Errorf("%q is not an action: use pause, resume or kill", action)
	}
	pid, err := Owner(dir)
	if err != nil {
		return err
	}
	b, err := json.Marshal(control{Action: action, At: time.Now().UTC()})
	if err != nil {
		return err
	}
	if err := writeAtomic(filepath.Join(dir, ControlFile), append(b, '\n')); err != nil {
		return err
	}
	if err := syscall.Kill(pid, ControlSignal); err != nil {
		return fmt.Errorf("signalling process %d: %w", pid, err)
	}
	return nil
}

// TakeControl reads and removes the action ControlFile in dir asks for, ""
// when there is none. Taking it by renaming it first means a request written
// meanwhile is kept for the next take.
func TakeControl(dir string) (string, error) {
	taken := filepath.Join(dir, ".control-"+strconv.Itoa(os.Getpid()))
	if err := os.Rename(filepath.Join(dir, ControlFile), taken); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return "", nil
		}
		return "", err
	}
	defer os.Remove(taken)
	b, err := os.ReadFile(taken)
	if err != nil {
		return "", err
	}
	var c control
	if err := json.Unmarshal(b, &c); err != nil {
		return "", fmt.Errorf("%s: %w", ControlFile, err)
	}
	if !slices.Contains(Actions, c.Action) {
		return "", fmt.Errorf("%s asks for %q, which is not an action", ControlFile, c.Action)
	}
	return c.Action, nil
}
