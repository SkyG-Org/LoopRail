package rundir

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"syscall"
	"time"
)

// ControlFile holds what a person asked of the process running a run from
// another process, one JSON request per line: Control and ControlAnswer
// append to it and signal that process, which takes every request in it.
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

// ActionAnswer is the action of a request that answers an open question,
// which ControlAnswer sends.
const ActionAnswer = "answer"

// Request is one request of ControlFile: an action of Actions, or
// ActionAnswer with its Answer.
type Request struct {
	Action string         `json:"action"`
	At     time.Time      `json:"at"`
	Answer *AnswerRequest `json:"answer,omitempty"`
}

// AnswerRequest answers the open question ID with an action, text or both.
// Reply names the file of the run folder the process running the run
// writes the outcome to, which AnswerReply reads.
type AnswerRequest struct {
	ID     string `json:"id"`
	Action string `json:"action,omitempty"`
	Text   string `json:"text,omitempty"`
	Reply  string `json:"reply"`
}

// Control asks the process running the run in dir to take action: it
// appends it to ControlFile and sends that process ControlSignal, only while
// it holds RunLock, so a PID left behind is never signalled.
func Control(dir, action string) error {
	if !slices.Contains(Actions, action) {
		return fmt.Errorf("%q is not an action: use pause, resume or kill", action)
	}
	return send(dir, Request{Action: action})
}

// ControlAnswer asks the process running the run in dir to answer the open
// question a.ID, as Control asks for an action, and returns the reply file
// it set, which AnswerReply reads once that process took the request.
func ControlAnswer(dir string, a AnswerRequest) (string, error) {
	if a.ID == "" || a.Action == "" && a.Text == "" {
		return "", errors.New("an answer needs a question id, and an action or text")
	}
	a.Reply = ".answer-" + strconv.Itoa(os.Getpid()) + "-" + strconv.FormatInt(time.Now().UnixNano(), 10) + ".json"
	return a.Reply, send(dir, Request{Action: ActionAnswer, Answer: &a})
}

func send(dir string, req Request) error {
	pid, err := Owner(dir)
	if err != nil {
		return err
	}
	req.At = time.Now().UTC()
	b, err := json.Marshal(req)
	if err != nil {
		return err
	}
	if err := appendControl(filepath.Join(dir, ControlFile), append(b, '\n')); err != nil {
		return err
	}
	if err := syscall.Kill(pid, ControlSignal); err != nil {
		return fmt.Errorf("signalling process %d: %w", pid, err)
	}
	return nil
}

// appendControl appends line to the control file at path under its lock.
// A file TakeControl renamed away meanwhile is not the one at path any
// more, and the line goes to a new one, so no request is lost.
func appendControl(path string, line []byte) error {
	for {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
		if err != nil {
			return err
		}
		if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
			f.Close()
			return err
		}
		if !samePath(f, path) {
			f.Close()
			continue
		}
		_, err = f.Write(line)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		return err
	}
}

// samePath says whether f is still the file at path.
func samePath(f *os.File, path string) bool {
	held, err := f.Stat()
	if err != nil {
		return false
	}
	now, err := os.Stat(path)
	return err == nil && os.SameFile(held, now)
}

// TakeControl reads and removes the requests ControlFile in dir holds,
// oldest first, none when there is no file. Taking it by renaming it first
// means a request written meanwhile is kept for the next take. A request it
// cannot read is left out and named in the error, beside those it can.
func TakeControl(dir string) ([]Request, error) {
	taken := filepath.Join(dir, ".control-"+strconv.Itoa(os.Getpid()))
	if err := os.Rename(filepath.Join(dir, ControlFile), taken); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	defer os.Remove(taken)
	f, err := os.Open(taken)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	// A request being appended as the file was renamed is written in full
	// before this lock is had.
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		return nil, err
	}
	b, err := io.ReadAll(f)
	if err != nil {
		return nil, err
	}
	var reqs []Request
	var errs []error
	dec := json.NewDecoder(bytes.NewReader(b))
	for {
		var r Request
		if err := dec.Decode(&r); err != nil {
			if !errors.Is(err, io.EOF) {
				errs = append(errs, fmt.Errorf("%s: %w", ControlFile, err))
			}
			break
		}
		switch {
		case r.Action == ActionAnswer && r.Answer != nil:
		case slices.Contains(Actions, r.Action):
		default:
			errs = append(errs, fmt.Errorf("%s asks for %q, which is not an action", ControlFile, r.Action))
			continue
		}
		reqs = append(reqs, r)
	}
	return reqs, errors.Join(errs...)
}

// AnswerOutcome is what the process running a run says of an answer
// request: Error is why it refused it, empty when it took it.
type AnswerOutcome struct {
	Error string `json:"error,omitempty"`
}

// ReplyAnswer writes the outcome of the answer request a to its reply file.
func ReplyAnswer(dir string, a AnswerRequest, refused error) error {
	if a.Reply == "" || filepath.Base(a.Reply) != a.Reply {
		return fmt.Errorf("answer request for %s names no reply file of the run folder", a.ID)
	}
	var out AnswerOutcome
	if refused != nil {
		out.Error = refused.Error()
	}
	b, err := json.Marshal(out)
	if err != nil {
		return err
	}
	return writeAtomic(filepath.Join(dir, a.Reply), append(b, '\n'))
}

// AnswerReply reads and removes the reply file of an answer request, false
// while the process running the run has not written it.
func AnswerReply(dir, reply string) (AnswerOutcome, bool, error) {
	var out AnswerOutcome
	path := filepath.Join(dir, reply)
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return out, false, nil
	}
	if err != nil {
		return out, false, err
	}
	os.Remove(path)
	if err := json.Unmarshal(b, &out); err != nil {
		return out, false, fmt.Errorf("%s: %w", reply, err)
	}
	return out, true, nil
}
