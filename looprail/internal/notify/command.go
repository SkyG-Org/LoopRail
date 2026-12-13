package notify

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/procgroup"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

const (
	// commandTimeout bounds each run of the notify command.
	commandTimeout = 10 * time.Second
	// commandQueue is how many notifications wait for the command; a full
	// queue drops what comes, but for the run's end, which endRoom more
	// places are kept for.
	commandQueue = 32
	// stderrTail is the most bytes of the command's stderr its failure's
	// log line keeps.
	stderrTail = 200
)

// HookVersion is the version of the JSON the notify command reads. Its
// fields are only ever added.
const HookVersion = 1

// HookEvent is the JSON object the notify command reads on stdin, one per
// notification. It leaves out the run's page, whose address holds its
// token.
type HookEvent struct {
	Version  int             `json:"version"`
	Event    string          `json:"event"`
	Group    string          `json:"group"`
	RunID    string          `json:"run_id,omitempty"`
	RunDir   string          `json:"run_dir,omitempty"`
	Title    string          `json:"title,omitempty"`
	Looprail string          `json:"looprail,omitempty"`
	Started  string          `json:"started,omitempty"`
	Step     string          `json:"step,omitempty"`
	Item     *int            `json:"item,omitempty"`
	Failed   string          `json:"failed,omitempty"`
	Resume   string          `json:"resume,omitempty"`
	Changes  *events.Changes `json:"changes,omitempty"`
	Count    int             `json:"count,omitempty"`
	Detail   string          `json:"detail,omitempty"`
	Summary  string          `json:"summary"`
	Body     string          `json:"body"`
	Time     string          `json:"time"`
}

// hookEvent is n as the notify command reads it, at at.
func hookEvent(n Notification, at time.Time) HookEvent {
	return HookEvent{Version: HookVersion, Event: n.Key, Group: n.Group, RunID: n.RunID, RunDir: n.RunDir,
		Title: n.Title, Looprail: n.Looprail, Started: n.Started, Step: n.Step, Item: n.Item, Failed: n.Failed,
		Resume: n.Resume, Changes: n.Changes, Count: n.Count, Detail: n.Detail, Summary: n.Summary(), Body: n.Body(),
		Time: at.UTC().Format(time.RFC3339)}
}

// commandSink runs the person's notify command for each notification, one
// at a time and in order, with the event as JSON on stdin. Its Send only
// queues, so a slow command holds up no other sink and no event.
type commandSink struct {
	command string
	timeout time.Duration
	log     func(string)

	queue chan []byte
	// stop drops what is queued and kills the command that runs.
	stop     chan struct{}
	stopOnce sync.Once
	done     chan struct{}

	mu       sync.Mutex
	dropping bool
	failing  bool
}

func newCommandSink(command string, timeout time.Duration, log func(string)) *commandSink {
	s := &commandSink{command: command, timeout: timeout, log: log, queue: make(chan []byte, commandQueue+endRoom),
		stop: make(chan struct{}), done: make(chan struct{})}
	go s.work()
	return s
}

// Send queues n for the command, and drops it when the queue is full, but
// for the run's end, which takes the room kept for it. The sink's worker
// is its only caller, so the queue's length only falls while Send reads
// it.
func (s *commandSink) Send(n Notification) (uint32, error) {
	payload, err := json.Marshal(hookEvent(n, time.Now()))
	if err != nil {
		return 0, err
	}
	// Only a queue with room below the run's end's says the command took
	// ops again.
	room := len(s.queue) < commandQueue
	if room || n.runEnd() {
		select {
		case s.queue <- payload:
			if room {
				s.setDropping(false)
			}
			return 0, nil
		default:
		}
	}
	if !s.setDropping(true) {
		s.log("notifications: the notify command is behind; a notification was dropped")
	}
	return 0, nil
}

// setDropping sets whether the queue drops, and says what it was.
func (s *commandSink) setDropping(v bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	was := s.dropping
	s.dropping = v
	return was
}

func (s *commandSink) Close(uint32) {}

func (s *commandSink) Caps() Caps { return Caps{} }

// Shutdown runs what is queued, for up to the command's timeout, then
// kills the command that runs and drops the rest.
func (s *commandSink) Shutdown() {
	close(s.queue)
	select {
	case <-s.done:
		return
	case <-time.After(s.timeout):
	}
	s.stopOnce.Do(func() { close(s.stop) })
	<-s.done
}

func (s *commandSink) work() {
	defer close(s.done)
	for payload := range s.queue {
		select {
		case <-s.stop:
			continue
		default:
		}
		err := runCommand(s.command, payload, s.timeout, s.stop)
		s.mu.Lock()
		first := err != nil && !s.failing
		s.failing = err != nil
		s.mu.Unlock()
		if first {
			s.log("notifications: the notify command failed: " + err.Error())
		}
	}
}

// errStopped is a command killed as the run ended.
var errStopped = errors.New("killed as the run ended")

// runCommand runs command with sh -c, payload on its stdin, in a process
// group of its own that is killed once it exits, at the timeout or when
// stop closes. Its output is dropped, but for the end of its stderr, which
// its error carries.
func runCommand(command string, payload []byte, timeout time.Duration, stop <-chan struct{}) error {
	group, err := procgroup.New()
	if err != nil {
		return err
	}
	defer group.Release()
	defer group.Kill()
	cmd := exec.Command(shell(), "-c", command)
	cmd.Stdin = bytes.NewReader(payload)
	stderr := &tail{max: stderrTail}
	cmd.Stderr = stderr
	cmd.WaitDelay = time.Second
	group.Join(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case err = <-exited:
	case <-timer.C:
		group.Kill()
		<-exited
		err = fmt.Errorf("no exit in %s, killed", timeout)
	case <-stop:
		group.Kill()
		<-exited
		err = errStopped
	}
	if err == nil {
		return nil
	}
	if text := stderr.text(); text != "" {
		return fmt.Errorf("%w: %s", err, text)
	}
	return err
}

// shell is the notify command's sh: /bin/sh, else sh from PATH.
func shell() string {
	if _, err := os.Stat("/bin/sh"); err == nil {
		return "/bin/sh"
	}
	return "sh"
}

// tail keeps the last max bytes written to it.
type tail struct {
	max int
	mu  sync.Mutex
	buf []byte
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, p...)
	if over := len(t.buf) - t.max; over > 0 {
		t.buf = t.buf[over:]
	}
	return len(p), nil
}

// text is what tail holds on one line.
func (t *tail) text() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return strings.Join(strings.Fields(strings.ToValidUTF8(string(t.buf), "")), " ")
}

// RunTestCommand runs command once with a sample event, as looprail notify
// test does, and returns its error: its exit status and the end of its
// stderr.
func RunTestCommand(command string) error {
	payload, err := json.Marshal(hookEvent(testNotification, time.Now()))
	if err != nil {
		return err
	}
	return runCommand(command, payload, commandTimeout, nil)
}
