package oprun

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/agent/harness"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/kinds"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator"
)

// When a notes worker replaces its session with a new one: once it took
// sessionTurns turns, or once its context passed 1/windowShare of the
// model's window. A harness that reports no window is replaced by its
// turns alone.
const (
	sessionTurns = 8
	windowShare  = 2
)

// startTries is how many sessions in a row may fail to start before the
// operator fails for the run.
const startTries = 3

// startBackoff is how long a worker waits before it starts a session again
// after one failed to start. Each failure in a row doubles it.
const startBackoff = time.Second

// jobTries is how many sessions take a job whose turn fails on an error:
// once more in a new one, then it is recorded as failed.
const jobTries = 2

// session is one agent session of the operator, with its own tool server
// and its own turn marker, that takes the turns of one worker.
type session struct {
	o   *Operator
	id  string
	out *kinds.Outside
	// log is the session's harness.log, and stderr what writes into it,
	// with the run's secrets hidden line by line.
	log    *os.File
	stderr io.WriteCloser
	// turns counts the turns it took. briefed says its first prompt went,
	// which holds the brief and the digest.
	turns   int
	briefed bool

	mu sync.Mutex
	// cur is its turn in progress, which its hooks reach.
	cur *turnState
	// used is the size of its context, and size its window's, as the
	// harness last reported them.
	used, size int
	// pending is the lines of the compactions it made while no turn was in
	// progress, which its next turn starts with. A session that closes with
	// some drops them: they are in its harness.log.
	pending []string
	// shown is where the line of each compaction end it showed went, by its
	// ID, so the figures that come after it replace it: an index in pending,
	// or a block of its turn in progress. It forgets a turn's as it ends.
	shown map[string]shownAt
}

// shownAt is where a compaction's line went: block n of turn t, or
// pending[n] when t is nil.
type shownAt struct {
	t *turnState
	n int
}

func (s *session) current() *turnState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cur
}

// setCurrent makes t its turn in progress, nil for none. A turn starts
// with the lines of the compactions made since the last one, before any
// line its hooks hear.
func (s *session) setCurrent(t *turnState) {
	s.mu.Lock()
	defer s.mu.Unlock()
	blocks := make([]int, len(s.pending))
	if t != nil {
		for i, line := range s.pending {
			blocks[i] = t.tr.add("looprail", line, false)
		}
		s.pending = nil
	}
	for id, at := range s.shown {
		if at.t == nil && t != nil {
			s.shown[id] = shownAt{t: t, n: blocks[at.n]}
		} else if at.t != nil {
			delete(s.shown, id)
		}
	}
	s.cur = t
}

func (s *session) hear(kind, text string, chunk bool) {
	if t := s.current(); t != nil {
		t.tr.add(kind, text, chunk)
	}
}

// compacted adds the line of a compaction to its turn in progress, or keeps
// it for its next turn when none is. An update replaces the line of the end
// it updates, while that is pending or in the turn in progress; it is
// dropped once that turn ended, and harness.log has it.
func (s *session) compacted(c harness.Compaction) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if c.Update {
		at, ok := s.shown[c.ID]
		delete(s.shown, c.ID)
		switch {
		case !ok:
		case at.t == nil:
			s.pending[at.n] = c.Line()
		case at.t == s.cur:
			at.t.tr.replace(at.n, "looprail", c.Line())
		}
		return
	}
	at := shownAt{t: s.cur}
	if s.cur == nil {
		at.n = len(s.pending)
		s.pending = append(s.pending, c.Line())
	} else {
		at.n = s.cur.tr.add("looprail", c.Line(), false)
	}
	if c.ID != "" && c.Status != harness.CompactionStarted && at.n >= 0 {
		if s.shown == nil {
			s.shown = map[string]shownAt{}
		}
		s.shown[c.ID] = at
	}
}

// open starts a session of the operator, read-only with its own tool
// server, in the time of one turn.
func (o *Operator) open(ctx context.Context) (*session, error) {
	ctx, cancel := context.WithTimeout(ctx, o.turnLimit)
	defer cancel()
	if err := os.MkdirAll(o.folder.Root(), 0o755); err != nil {
		return nil, err
	}
	log, err := os.OpenFile(filepath.Join(o.folder.Root(), "harness.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, err
	}
	o.mu.Lock()
	o.sessions++
	s := &session{o: o, id: strconv.Itoa(os.Getpid()) + "-" + strconv.Itoa(o.sessions), log: log, stderr: kinds.HidingWriter(log, o.hide)}
	o.mu.Unlock()
	s.out, err = kinds.StartOutside(ctx, kinds.OutsideSpec{
		File: o.cfg.File, Agent: o.cfg.File.Operator.Agent, Name: "operator", Cwd: o.cwd, RunDir: o.dir,
		Servers: []harness.MCPServer{operator.ToolServer(o.cfg.Self, o.dir, kinds.SecretEnv(o.cfg.File), s.id)},
		Thought: func(text string) { s.hear("thought", text, true) },
		Message: func(text string) { s.hear("message", text, true) },
		Tool:    func(text string) { s.hear("tool", text, false) },
		OnTool: func(e harness.ToolEvent) {
			if e.State == harness.ToolEnded || e.State == harness.ToolFailed {
				if t := s.current(); t != nil {
					t.read()
				}
			}
		},
		OnContext: func(used, size int) {
			s.mu.Lock()
			s.used, s.size = used, size
			t := s.cur
			s.mu.Unlock()
			if t == nil || t.tokens <= 0 {
				return
			}
			// What the turn journalled so far says whether it concluded. The
			// turn is checked while it is still current, so its marker is
			// never written once it ended.
			t.read()
			s.mu.Lock()
			defer s.mu.Unlock()
			if s.cur == t {
				t.context(used, size)
			}
		},
		OnCompaction: s.compacted,
		Instead:      operator.Instead,
		Stderr:       s.stderr,
	})
	if err != nil {
		s.closeLog()
		return nil, fmt.Errorf("the operator's agent: %w", err)
	}
	return s, nil
}

// close ends the session and removes its turn marker. A nil session is
// none.
func (s *session) close() {
	if s == nil {
		return
	}
	s.out.Close()
	s.closeLog()
	s.o.folder.ClearCurrent(s.id)
}

// closeLog writes what is left of the harness's stderr, hidden, into
// harness.log and closes it.
func (s *session) closeLog() {
	s.stderr.Close()
	s.log.Close()
}

// window is the size of the session's window as the harness last reported
// it, 0 when it reported none.
func (s *session) window() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.size
}

// contextUsed is the size of the session's context as the harness last
// reported it.
func (s *session) contextUsed() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.used
}

// spent says why the session is to be replaced once its turn ended, empty
// while it may take another.
func (s *session) spent() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case s.turns >= sessionTurns:
		return fmt.Sprintf("it took %d turns", s.turns)
	case s.size > 0 && s.used*windowShare > s.size:
		return fmt.Sprintf("its context of %d tokens passed 1/%d of its window of %d", s.used, windowShare, s.size)
	}
	return ""
}

// start opens a session for a worker of the live operator. A session that
// fails to start is tried again after a wait that grows with the failures in
// a row; once startTries in a row failed, across every worker, the operator
// fails for the run. The failures of the workers that fail while a wait is
// pending count as one with it, and they wait for it too, so workers that
// fail together still wait before they try again. The first session to
// start records that the operator started.
func (o *Operator) start() (*session, error) {
	for {
		s, err := o.open(o.ctx)
		if o.ctx.Err() != nil {
			s.close()
			return nil, errStopped
		}
		o.mu.Lock()
		if err != nil {
			now := time.Now()
			if !now.Before(o.startRetry) {
				o.startFails++
				if o.startFails >= startTries {
					o.mu.Unlock()
					o.fail(err)
					return nil, err
				}
				o.startRetry = now.Add(o.startWait(o.startFails))
			}
			retry := o.startRetry
			o.mu.Unlock()
			if !o.backoff(time.Until(retry)) {
				return nil, errStopped
			}
			continue
		}
		o.startFails, o.startRetry = 0, time.Time{}
		first := !o.started
		o.started = true
		o.mu.Unlock()
		if first {
			o.emit(engine.OperatorEvent{Kind: engine.OperatorStarted, Text: "the operator started"})
		}
		return s, nil
	}
}

// startWait is how long a worker waits before the next start once fails
// sessions in a row failed to start: the operator's backoff after the first,
// twice that after the second.
func (o *Operator) startWait(fails int) time.Duration {
	return o.startBackoff << (fails - 1)
}

// backoff waits d, and is false when the operator stopped first.
func (o *Operator) backoff(d time.Duration) bool {
	if o.cfg.backoff != nil {
		return o.cfg.backoff(o.ctx, d)
	}
	return wait(o.ctx, d)
}

// wait waits d, and is false when ctx ended first.
func wait(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-ctx.Done():
		return false
	}
}

// replace closes s and records why its worker starts a new one.
func (o *Operator) replace(s *session, why string) {
	s.close()
	o.emit(engine.OperatorEvent{Kind: engine.OperatorReplaced, Text: "replaced a session: " + why})
}

// worker takes the jobs of lane id until the operator stops: a fresh lane
// each in a new session, the notes lane in a session it keeps until spent.
func (o *Operator) worker(id laneID) {
	defer o.wg.Done()
	var s *session
	defer func() { s.close() }()
	for {
		j := o.next(id)
		if j == nil {
			return
		}
		s = o.run(id, s, j)
	}
}

// run takes j in s, or in a new session when s is nil, and returns the
// session the worker keeps. A turn that fails on an error closes its
// session, and a new one takes the job once more; a job that failed
// jobTries times is recorded as failed, and the operator goes on.
func (o *Operator) run(id laneID, s *session, j *job) *session {
	for try := 1; ; try++ {
		if s == nil {
			var err error
			if s, err = o.start(); err != nil {
				rec := turnResult{err: err}
				if err == errStopped {
					rec = turnResult{cancelled: true}
				}
				o.closeTurn(j, rec)
				j.finish(turnResult{err: errStopped})
				return nil
			}
		}
		res := o.take(o.ctx, s, j)
		if res.err != nil && o.ctx.Err() == nil {
			o.replace(s, "its turn failed: "+o.hide(res.err.Error()))
			s = nil
			if try < jobTries && res.turn != nil && !j.stopped() {
				o.retried(j, res)
				continue
			}
			o.closeTurn(j, res)
			j.finish(res)
			return nil
		}
		res = o.settle(j, res)
		o.closeTurn(j, res)
		j.finish(res)
		// A session whose prompt was cancelled is not kept: its harness may
		// read that prompt's session/cancel after the next prompt went out,
		// and cancel the next one instead.
		if o.lanes[id].fresh || res.cancelled && res.turn != nil {
			s.close()
			return nil
		}
		if why := s.spent(); why != "" {
			o.replace(s, why)
			return nil
		}
		return s
	}
}
