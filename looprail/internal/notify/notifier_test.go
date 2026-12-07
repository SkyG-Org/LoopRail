package notify

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

// fakeSink records what it is asked, and can fail or block.
type fakeSink struct {
	caps Caps

	mu     sync.Mutex
	sent   []Notification
	closed []uint32
	calls  int
	next   uint32
	err    error
	block  chan struct{}
}

func (f *fakeSink) Send(n Notification) (uint32, error) {
	if f.block != nil {
		<-f.block
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.err != nil {
		return 0, f.err
	}
	f.sent = append(f.sent, n)
	if n.Replaces() != 0 {
		return n.Replaces(), nil
	}
	f.next++
	return f.next, nil
}

func (f *fakeSink) Close(id uint32) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closed = append(f.closed, id)
}

func (f *fakeSink) Caps() Caps { return f.caps }

func (f *fakeSink) keys() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, n := range f.sent {
		k := n.Key
		if n.Count > 0 {
			k = fmt.Sprintf("%s=%d", k, n.Count)
		}
		if n.Replaces() != 0 {
			k += "@" + fmt.Sprint(n.Replaces())
		}
		out = append(out, k)
	}
	return out
}

// lines is the event lines, each ending in a newline, as the runner writes
// them.
func lines(ls ...string) []byte { return []byte(strings.Join(ls, "\n") + "\n") }

func TestNotifierNeverBlocksTheWriter(t *testing.T) {
	block := make(chan struct{})
	sink := &fakeSink{block: block, caps: Caps{Replace: true, Close: true}}
	n := Start(Config{Settings: Settings{Events: Keys()}, Sinks: []Sink{sink}, timeout: time.Hour, wait: 10 * time.Millisecond})
	wrote := make(chan struct{})
	go func() {
		defer close(wrote)
		n.Write(lines(running))
		for i := range 5000 {
			n.Write(lines(fmt.Sprintf(`{"event":"question","id":"q%d","step":"a","ask":"?"}`, i)))
		}
		n.Close()
	}()
	if !waitfor.Until(func() bool {
		select {
		case <-wrote:
			return true
		default:
			return false
		}
	}) {
		t.Fatal("a sink that blocks held up the writer")
	}
	close(block)
}

func TestNotifierHoldsAFailedStepForItsQuestion(t *testing.T) {
	sink := &fakeSink{caps: Caps{Replace: true, Close: true}}
	n := Start(Config{Settings: Settings{Events: DefaultEvents()}, Sinks: []Sink{sink}, hold: 50 * time.Millisecond})
	n.Write(lines(running,
		`{"event":"step","step":"ci","status":"failed","loops":1}`,
		`{"event":"question","id":"q1","step":"ci","ask":"?","failure":{"error":"e"}}`,
		`{"event":"step","step":"lint","status":"failed","loops":1}`))
	waitfor.WaitFor(t, "the failed step with no question", func() bool { return len(sink.keys()) == 2 })
	n.Write(lines(`{"event":"closed","id":"q1"}`, `{"event":"done","exit":1,"end":"failed"}`))
	n.Close()
	if got := fmt.Sprint(sink.keys()); got != "[question.failure step.failed done.failed]" {
		t.Errorf("sent %s", got)
	}
	if fmt.Sprint(sink.closed) != "[1]" {
		t.Errorf("closed %v, want the question's", sink.closed)
	}
}

func TestNotifierUnattendedHoldsNothing(t *testing.T) {
	sink := &fakeSink{}
	n := Start(Config{Settings: Settings{Events: DefaultEvents()}, Sinks: []Sink{sink}, Unattended: true})
	n.Write(lines(running, `{"event":"step","step":"ci","status":"failed","loops":1}`))
	waitfor.WaitFor(t, "the failed step", func() bool { return len(sink.keys()) == 1 })
	n.Close()
}

func TestNotifierOffStartsNothing(t *testing.T) {
	var n *Notifier = Start(Config{Settings: Settings{}})
	if n != nil {
		t.Fatal("a notifier with no events started")
	}
	n.Write([]byte(running))
	n.Close()
}

// clock is a time a test moves on.
type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

// syncDispatcher is a dispatcher whose take applies what it queued before
// it returns, in place of the sinks' workers.
type syncDispatcher struct{ *dispatcher }

func (d syncDispatcher) take(note Notification) {
	d.dispatcher.take(note)
	for _, s := range d.sinks {
		for len(s.queue) > 0 {
			d.apply(s, <-s.queue)
		}
	}
}

func newDispatcher(c *clock, logged *[]string, sinks ...Sink) syncDispatcher {
	cfg := Config{now: c.now, Log: func(l string) { *logged = append(*logged, l) }}
	cfg.defaults()
	d := &dispatcher{cfg: cfg}
	for _, s := range sinks {
		d.sinks = append(d.sinks, &sinkState{sink: s, ids: map[string]uint32{}, queue: make(chan op, sendQueue+endRoom)})
	}
	return syncDispatcher{d}
}

func TestASinkThatIsBehindIsLoggedOnce(t *testing.T) {
	c := &clock{t: time.Unix(1000, 0)}
	var logged []string
	d := newDispatcher(c, &logged, &fakeSink{})
	// A close is never rate limited, so each one is queued.
	closing := Notification{ref: "q", close: true}
	for range sendQueue + 3 {
		d.dispatcher.take(closing)
	}
	if len(logged) != 1 || !strings.Contains(logged[0], "dropped") {
		t.Errorf("logged %v, want one line for the drops", logged)
	}
	<-d.sinks[0].queue
	d.dispatcher.take(closing)
	d.dispatcher.take(closing)
	if len(logged) != 2 {
		t.Errorf("logged %v, want a second line once it fell behind again", logged)
	}
}

func TestASinkThatIsBehindStillGetsTheRunsEnd(t *testing.T) {
	c := &clock{t: time.Unix(1000, 0)}
	var logged []string
	sink := &fakeSink{}
	d := newDispatcher(c, &logged, sink)
	d.cfg.limit = 1000
	// No worker reads the queue until the run ends, as with a sink that is
	// behind.
	for i := range sendQueue + 3 {
		d.dispatcher.take(Notification{Key: "step.failed", Group: GroupError, Step: fmt.Sprint(i)})
	}
	d.dispatcher.take(Notification{Key: "done.failed", Group: GroupDone})
	d.dispatcher.take(Notification{Key: "step.failed", Group: GroupError, Step: "after"})
	s := d.sinks[0]
	close(s.queue)
	d.serve(s, func() (Sink, error) { return sink, nil })
	got := sink.keys()
	if len(got) != sendQueue+1 || got[sendQueue] != "done.failed" || sink.sent[sendQueue-1].Step != fmt.Sprint(sendQueue-1) {
		t.Errorf("sent %v, want the first %d and then the run's end", got, sendQueue)
	}
	if len(logged) != 1 || !strings.Contains(logged[0], "dropped") {
		t.Errorf("logged %v, want one line for the drops", logged)
	}
}

func TestRateLimitCoalescesPerGroup(t *testing.T) {
	c := &clock{t: time.Unix(1000, 0)}
	var logged []string
	sink := &fakeSink{caps: Caps{Replace: true, Close: true}}
	d := newDispatcher(c, &logged, sink)
	for range 8 {
		d.take(Notification{Key: "step.item-failed", Group: GroupError})
	}
	for range 3 {
		d.take(Notification{Key: "question.human", Group: GroupNeedsInput})
	}
	want := "[step.item-failed step.item-failed step.item-failed step.item-failed step.item-failed " +
		"summary.error=1 summary.error=2@6 summary.error=3@6 summary.needs-input=1 summary.needs-input=2@7 summary.needs-input=3@7]"
	if got := fmt.Sprint(sink.keys()); got != want {
		t.Errorf("sent\n%s\nwant\n%s", got, want)
	}
	d.take(Notification{Key: "done.failed", Group: GroupDone, Failed: "lint"})
	if got := sink.sent[len(sink.sent)-1]; got.Key != "done.failed" || got.Count != 0 || got.Failed != "lint" {
		t.Errorf("the run's end past the limit sent %v", sink.keys()[len(sink.keys())-1])
	}
	c.t = c.t.Add(rateWindow)
	d.take(Notification{Key: "step.item-failed", Group: GroupError})
	if got := sink.keys(); got[len(got)-1] != "step.item-failed" {
		t.Errorf("a new window sent %v", got[len(got)-1])
	}
}

func TestRateLimitWithoutReplaceRaisesOneSummary(t *testing.T) {
	c := &clock{t: time.Unix(1000, 0)}
	var logged []string
	sink := &fakeSink{}
	d := newDispatcher(c, &logged, sink)
	for range 9 {
		d.take(Notification{Key: "step.failed", Group: GroupError})
	}
	if got := fmt.Sprint(sink.keys()); !strings.HasSuffix(got, "step.failed summary.error=1]") || len(sink.keys()) != 6 {
		t.Errorf("sent %s", got)
	}
}

func TestASinkWithNoCapsGetsNoCloseNoRevisionNoClick(t *testing.T) {
	c := &clock{t: time.Unix(1000, 0)}
	var logged []string
	sink := &fakeSink{}
	d := newDispatcher(c, &logged, sink)
	d.take(Notification{Key: "question.failure", Group: GroupNeedsInput, ref: "q1", WebURL: "http://127.0.0.1:1/t/"})
	d.take(Notification{Key: "question.failure", Group: GroupNeedsInput, ref: "q1", revise: true})
	d.take(Notification{ref: "q1", close: true})
	if len(sink.sent) != 1 || sink.sent[0].WebURL != "" || len(sink.closed) != 0 {
		t.Errorf("sent %v (click %q), closed %v", sink.keys(), sink.sent[0].WebURL, sink.closed)
	}
}

func TestASinkThatFailsIsLoggedOnce(t *testing.T) {
	c := &clock{t: time.Unix(1000, 0)}
	var logged []string
	never := &fakeSink{err: errors.New("no notification server")}
	d := newDispatcher(c, &logged, never)
	for range 3 {
		d.take(Notification{Key: "done.passed", Group: GroupDone})
		c.t = c.t.Add(2 * retryAfter)
	}
	if never.calls != 3 || len(logged) != 1 {
		t.Errorf("a sink that never worked: %d calls, logged %v; want it tried again each minute and 1 line", never.calls, logged)
	}

	logged = nil
	worked := &fakeSink{}
	d = newDispatcher(c, &logged, worked)
	d.take(Notification{Key: "done.passed", Group: GroupDone})
	worked.err = errors.New("the server went away")
	c.t = c.t.Add(rateWindow)
	d.take(Notification{Key: "done.passed", Group: GroupDone})
	d.take(Notification{Key: "done.passed", Group: GroupDone})
	if worked.calls != 2 || len(logged) != 1 {
		t.Errorf("a sink that worked then failed: %d calls, logged %v; want 2 calls and 1 line", worked.calls, logged)
	}
	c.t = c.t.Add(retryAfter)
	worked.err = nil
	d.take(Notification{Key: "done.passed", Group: GroupDone})
	if worked.calls != 3 {
		t.Errorf("not tried again after a minute: %d calls", worked.calls)
	}
}

func TestASinkThatHangsTimesOut(t *testing.T) {
	c := &clock{t: time.Unix(1000, 0)}
	var logged []string
	sink := &fakeSink{block: make(chan struct{})}
	d := newDispatcher(c, &logged, sink)
	d.cfg.timeout = 10 * time.Millisecond
	d.take(Notification{Key: "done.passed", Group: GroupDone})
	if len(logged) != 1 || !strings.Contains(logged[0], "no answer") {
		t.Errorf("logged %v", logged)
	}
	close(sink.block)
}

func TestNotifierWithNoBusLogsOneLine(t *testing.T) {
	var mu sync.Mutex
	var logged []string
	n := Start(Config{Settings: Settings{Events: Keys()}, Log: func(l string) {
		mu.Lock()
		defer mu.Unlock()
		logged = append(logged, l)
	}, newSink: func(Settings) (Sink, error) { return nil, ErrNoBus }})
	n.Write(lines(running, `{"event":"question","id":"q1","step":"a","ask":"?"}`, `{"event":"done","exit":0,"end":"passed"}`))
	n.Close()
	mu.Lock()
	defer mu.Unlock()
	if fmt.Sprint(logged) != "[notifications: no session bus]" {
		t.Errorf("logged %q", logged)
	}
}

func TestATestBinaryNeverReachesTheDesktop(t *testing.T) {
	if _, err := platformSink(Settings{Events: Keys()}); !errors.Is(err, errTestBinary) {
		t.Errorf("platformSink in a test binary: %v", err)
	}
	if _, err := SendTest(Settings{}); !errors.Is(err, errTestBinary) {
		t.Errorf("SendTest in a test binary: %v", err)
	}
}
