package notify

import (
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

const (
	// lineQueue is how many event lines wait to be classified, and
	// sendQueue how many notifications wait for each sink; a full queue
	// drops what comes, but for the run's end, which endRoom more places
	// are kept for.
	lineQueue = 1024
	sendQueue = 32
	endRoom   = 1
	// sinkTimeout bounds every call of a sink.
	sinkTimeout = 2 * time.Second
	// failureHold is how long a failed step's notification waits for the
	// question that would ask about it. A failure question waits for the
	// summary of the agent's live session, which takes up to 10 seconds.
	failureHold = 12 * time.Second
	// rateWindow and rateLimit are the rate limit: at most rateLimit
	// notifications per rateWindow, and one summary per group beyond.
	rateWindow = 10 * time.Second
	rateLimit  = 5
	// retryAfter is how long a sink that failed rests before it is tried
	// again.
	retryAfter = time.Minute
	// closeWait bounds how long Close waits for the last notifications,
	// and the notify command's timeout more when there is one.
	closeWait = 3 * time.Second
)

// Config is what a Notifier runs with.
type Config struct {
	Settings Settings
	// Looprail names the run's looprail, until its design event does.
	Looprail string
	// Since is when the runner started.
	Since time.Time
	// Unattended is a run that asks nobody, whose failed steps are not
	// held back for a question.
	Unattended bool
	// Sinks are where notifications go; nil is the platform's own sink,
	// where it has one, and the notify command, when Settings names one.
	Sinks []Sink
	// Log writes one line to the run's log.
	Log func(line string)

	hold, window, timeout, retry, wait, cmdTimeout time.Duration
	limit                                          int
	now                                            func() time.Time
	// newSink makes the sink when Sinks is nil, platformSink by default.
	newSink func(Settings) (Sink, error)
}

func (c *Config) defaults() {
	if c.Log == nil {
		c.Log = func(string) {}
	}
	if c.hold == 0 {
		c.hold = failureHold
	}
	if c.Unattended {
		c.hold = -1
	}
	if c.window == 0 {
		c.window = rateWindow
	}
	if c.limit == 0 {
		c.limit = rateLimit
	}
	if c.timeout == 0 {
		c.timeout = sinkTimeout
	}
	if c.retry == 0 {
		c.retry = retryAfter
	}
	if c.cmdTimeout == 0 {
		c.cmdTimeout = commandTimeout
	}
	if c.wait == 0 {
		c.wait = closeWait
		if c.Settings.Command != "" {
			c.wait += c.cmdTimeout
		}
	}
	if c.now == nil {
		c.now = time.Now
	}
	if c.newSink == nil {
		c.newSink = platformSink
	}
}

// Notifier reads a run's event lines and notifies. Its Write never blocks.
type Notifier struct {
	cfg    Config
	lines  chan []byte
	out    chan Notification
	closed chan struct{}
	done   chan struct{}
	once   sync.Once
}

// Start starts a notifier, or returns nil when the settings notify
// nothing: a nil Notifier writes and closes as a no-op, and opens no
// connection.
func Start(cfg Config) *Notifier {
	if !cfg.Settings.On() {
		return nil
	}
	cfg.defaults()
	n := &Notifier{cfg: cfg, lines: make(chan []byte, lineQueue), out: make(chan Notification, sendQueue),
		closed: make(chan struct{}), done: make(chan struct{})}
	go n.classify()
	go n.dispatch()
	return n
}

// Write takes one or more event lines, as the runner writes them. It
// copies them, and drops them when the queue is full.
func (n *Notifier) Write(p []byte) (int, error) {
	if n == nil {
		return len(p), nil
	}
	select {
	case <-n.closed:
		return len(p), nil
	default:
	}
	select {
	case n.lines <- slices.Clone(p):
	default:
	}
	return len(p), nil
}

// Close sends what is left, closes what still waits, and returns once the
// sinks are done or a short while passed.
func (n *Notifier) Close() {
	if n == nil {
		return
	}
	n.once.Do(func() { close(n.closed) })
	select {
	case <-n.done:
	case <-time.After(n.cfg.wait):
	}
}

// held is a notification held back, with when it goes.
type held struct {
	n  Notification
	at time.Time
}

// classify turns the lines into notifications, holds back the failed
// steps' for their question, and hands the rest on.
func (n *Notifier) classify() {
	defer close(n.out)
	st := NewState(n.cfg.Settings, n.cfg.Looprail, n.cfg.Since)
	var holding []held
	timer := time.NewTimer(time.Hour)
	defer timer.Stop()
	rearm := func() {
		timer.Stop()
		if len(holding) > 0 {
			timer.Reset(max(time.Until(holding[0].at), 0))
		}
	}
	flush := func() {
		for _, h := range holding {
			n.hand(h.n)
		}
		holding = nil
	}
	take := func(line []byte) {
		for _, raw := range splitLines(line) {
			l, err := events.Decode(raw)
			if err != nil {
				continue
			}
			if l.Name == "done" {
				flush()
			}
			for _, note := range Classify(l, st) {
				if len(note.cancel) > 0 {
					holding = slices.DeleteFunc(holding, func(h held) bool {
						return slices.ContainsFunc(h.n.hold, func(k string) bool { return slices.Contains(note.cancel, k) })
					})
				}
				switch {
				case note.Key == "" && !note.close:
				case len(note.hold) > 0 && n.cfg.hold > 0:
					holding = append(holding, held{n: note, at: time.Now().Add(n.cfg.hold)})
				default:
					n.hand(note)
				}
			}
		}
		rearm()
	}
	for {
		select {
		case line := <-n.lines:
			take(line)
		case <-timer.C:
			now := time.Now()
			for len(holding) > 0 && !holding[0].at.After(now) {
				n.hand(holding[0].n)
				holding = holding[1:]
			}
			rearm()
		case <-n.closed:
		drain:
			for {
				select {
				case line := <-n.lines:
					take(line)
				default:
					break drain
				}
			}
			flush()
			return
		}
	}
}

func splitLines(p []byte) [][]byte {
	var out [][]byte
	for len(p) > 0 {
		i := slices.Index(p, '\n')
		if i < 0 {
			out = append(out, p)
			break
		}
		if i > 0 {
			out = append(out, p[:i])
		}
		p = p[i+1:]
	}
	return out
}

// hand gives n to the sinks' queue, or drops it when the queue is full. The
// run's end waits for room instead: the dispatcher never blocks, so it
// waits only for the dispatcher to take what is ahead of it.
func (n *Notifier) hand(note Notification) {
	if note.runEnd() {
		n.out <- note
		return
	}
	select {
	case n.out <- note:
	default:
	}
}

// opKind is what an op asks of a sink.
type opKind int

const (
	// opSend shows a notification.
	opSend opKind = iota
	// opRevise replaces the sink's notification of note.ref, where it can.
	opRevise
	// opClose closes the sink's notification of note.ref.
	opClose
)

// op is one thing the dispatcher asks of every sink.
type op struct {
	kind opKind
	note Notification
}

// sinkState is how one sink fares. Only the sink's own worker touches it,
// but for queue and dropping, which only the dispatcher does.
type sinkState struct {
	sink Sink
	// failed is set while the sink fails, whether it ever worked or not: it
	// rests until retryAt, and is never switched off for the run.
	failed  bool
	retryAt time.Time
	ids     map[string]uint32
	// queue feeds the sink's worker. It holds sendQueue ops and endRoom
	// more, which only the run's end may take.
	queue chan op
	// dropping is set while the queue is full, so a sink that is behind is
	// logged once.
	dropping bool
}

// window is the rate limit's window.
type window struct {
	start time.Time
	sent  int
	// summary holds each group's summary of the window.
	summary map[string]*Notification
	n       int
}

// opens are the sinks this notifier sends to, each opened by its own
// worker, so a sink slow to connect holds up no other.
func (n *Notifier) opens() []func() (Sink, error) {
	var opens []func() (Sink, error)
	if n.cfg.Sinks != nil {
		for _, s := range n.cfg.Sinks {
			opens = append(opens, func() (Sink, error) { return s, nil })
		}
		return opens
	}
	opens = append(opens, func() (Sink, error) { return n.cfg.newSink(n.cfg.Settings) })
	if n.cfg.Settings.Command != "" {
		opens = append(opens, func() (Sink, error) {
			return newCommandSink(n.cfg.Settings.Command, n.cfg.cmdTimeout, n.cfg.Log), nil
		})
	}
	return opens
}

func (n *Notifier) dispatch() {
	defer close(n.done)
	d := &dispatcher{cfg: n.cfg}
	var wg sync.WaitGroup
	for _, open := range n.opens() {
		s := &sinkState{ids: map[string]uint32{}, queue: make(chan op, sendQueue+endRoom)}
		d.sinks = append(d.sinks, s)
		wg.Go(func() { d.serve(s, open) })
	}
	for note := range n.out {
		d.take(note)
	}
	for _, s := range d.sinks {
		close(s.queue)
	}
	wg.Wait()
}

// serve opens s's sink and hands it its ops in order. A sink that cannot
// open is logged once, and its ops are dropped; the other sinks go on.
func (d *dispatcher) serve(s *sinkState, open func() (Sink, error)) {
	sink, err := open()
	if err != nil {
		d.cfg.Log("notifications: " + err.Error())
		for range s.queue {
		}
		return
	}
	s.sink = sink
	if c, ok := sink.(interface{ Shutdown() }); ok {
		defer c.Shutdown()
	}
	for o := range s.queue {
		d.apply(s, o)
	}
}

// dispatcher hands notifications to the sinks under the rate limit.
type dispatcher struct {
	cfg   Config
	sinks []*sinkState
	win   window
}

func (d *dispatcher) take(note Notification) {
	switch {
	case note.close:
		d.each(op{kind: opClose, note: note})
	case note.revise:
		d.each(op{kind: opRevise, note: note})
	default:
		// The run's end always says how it ended: it is never folded
		// into a summary, nor counted against the limit.
		if !note.runEnd() && !d.allow() {
			d.summarise(note)
			return
		}
		d.each(op{kind: opSend, note: note})
	}
}

// each hands o to every sink, and drops it for a sink that is behind, with
// one line in the log until the sink takes ops again. The run's end takes
// the room kept for it, so a sink that is behind still learns the run
// ended. The dispatcher is a queue's only sender, so its length only falls
// while each reads it.
func (d *dispatcher) each(o op) {
	end := o.kind == opSend && o.note.runEnd()
	for _, s := range d.sinks {
		// Only a queue with room below the run's end's says the sink took
		// ops again.
		room := len(s.queue) < sendQueue
		if room || end {
			select {
			case s.queue <- o:
				if room {
					s.dropping = false
				}
				continue
			default:
			}
		}
		if !s.dropping {
			d.cfg.Log("notifications: a notifier is behind; a notification was dropped")
		}
		s.dropping = true
	}
}

// apply does o on s, without what s cannot do.
func (d *dispatcher) apply(s *sinkState, o op) {
	caps := s.sink.Caps()
	switch o.kind {
	case opClose:
		id := s.ids[o.note.ref]
		delete(s.ids, o.note.ref)
		if id != 0 && caps.Close && d.usable(s) {
			d.call(s, func() error { s.sink.Close(id); return nil })
		}
	case opRevise:
		if id := s.ids[o.note.ref]; id != 0 && caps.Replace {
			d.send(s, o.note, id)
		}
	default:
		d.send(s, o.note, 0)
	}
}

// allow counts note against the rate limit, and says whether it goes.
func (d *dispatcher) allow() bool {
	now := d.cfg.now()
	if d.win.start.IsZero() || now.Sub(d.win.start) >= d.cfg.window {
		d.win = window{start: now, summary: map[string]*Notification{}, n: d.win.n + 1}
	}
	if d.win.sent < d.cfg.limit {
		d.win.sent++
		return true
	}
	return false
}

// summarise counts note in its group's summary of the window: the first
// raises the summary, and the rest update it in place where a sink can.
func (d *dispatcher) summarise(note Notification) {
	sum := d.win.summary[note.Group]
	first := sum == nil
	if first {
		sum = &Notification{Key: "summary." + note.Group, Group: note.Group, Title: note.Title, Looprail: note.Looprail,
			RunID: note.RunID, RunDir: note.RunDir, Started: note.Started, WebURL: note.WebURL,
			ref: fmt.Sprintf("summary|%s|%d", note.Group, d.win.n)}
		d.win.summary[note.Group] = sum
	}
	sum.Count++
	if first {
		d.each(op{kind: opSend, note: *sum})
		return
	}
	d.each(op{kind: opRevise, note: *sum})
}

// send hands note to s, in place of its notification replaces, without
// what s cannot do.
func (d *dispatcher) send(s *sinkState, note Notification, replaces uint32) {
	if !d.usable(s) {
		return
	}
	caps := s.sink.Caps()
	if !caps.Actions {
		note.WebURL = ""
	}
	if !caps.Replace {
		replaces = 0
	}
	note.replaces = replaces
	var id uint32
	if !d.call(s, func() error {
		var err error
		id, err = s.sink.Send(note)
		return err
	}) {
		return
	}
	if note.ref != "" && id != 0 {
		s.ids[note.ref] = id
	}
}

// usable says whether s is worth a call now.
func (d *dispatcher) usable(s *sinkState) bool {
	return !s.failed || !d.cfg.now().Before(s.retryAt)
}

// call calls f on s within the timeout, and says whether it worked. A sink
// that fails is logged once, and is tried again after a while, whether it
// ever worked or not: it is never switched off for the run.
func (d *dispatcher) call(s *sinkState, f func() error) bool {
	result := make(chan error, 1)
	go func() { result <- f() }()
	var err error
	select {
	case err = <-result:
	case <-time.After(d.cfg.timeout):
		err = fmt.Errorf("no answer in %s", d.cfg.timeout)
	}
	if err == nil {
		s.failed = false
		return true
	}
	if !s.failed {
		d.cfg.Log("notifications: " + err.Error())
	}
	s.failed = true
	s.retryAt = d.cfg.now().Add(d.cfg.retry)
	return false
}
