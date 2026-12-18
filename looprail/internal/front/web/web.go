// Package web is the --web front end: it serves the page render.Live
// draws, whose scripts draw the looprail from the run's design event, and
// follows a run a runner runs, as a front end
// of attach on front/model. It builds the messages the page reads from the
// model and what each event changed, follows the run's log folders and the
// operator's turns through the content reader for what no event carries,
// and hands each answer, input, control and question to the operator a
// person posts to the runner as a reply.
package web

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"sync"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/askhuman"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/attach"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/content"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/gen"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/render"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/web/simple"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

const (
	recentEntries = 80
	// itemEntries is how many lines each item of a for_each step keeps.
	itemEntries  = 40
	trailLines   = 10
	clientBuffer = 1024
	keepAlive    = 15 * time.Second
	// reflectWait is how long the server stays up after the run ended, with
	// no page open, for a page to connect or reconnect and ask the operator
	// or have it reflect.
	reflectWait = 2 * time.Minute
	// tailEvery is how often the server reads the run's logs and the
	// operator's running turns, which no event carries.
	tailEvery = 250 * time.Millisecond
	// outcomeWait bounds how long a post waits for the outcome of the reply
	// it appended when the run sends no event that names it.
	outcomeWait = 3 * time.Second
)

// Mode is the mode the replies of the page name.
const Mode = "web"

// AfterEnd is what the page does once the run ended and no runner takes a
// reply: the command line opens the operator on the run folder dir, as
// looprail runs ask and looprail runs reflect do, and Title writes the title a
// person gives the run there and returns the title in force. Any may be
// nil.
type AfterEnd struct {
	Ask     func(ctx context.Context, dir, question string) (answer, path string, err error)
	Reflect func(ctx context.Context, dir string) (reflection, path string, err error)
	Title   func(ctx context.Context, dir, title string) (shown string, err error)
}

// Page is what the page shows beyond the run's events: the home's kind
// limits, which its Setup view shows, and the static inputs the invocation
// gave, which the inputs form shows, and the newer release beside the
// version. Each may be empty. The folder the run
// started in, which the header's paths are shown relative to, comes from
// the Project the run's record names.
type Page struct {
	Kinds     map[string]int
	Given     map[string]any
	UpdateURL string
	// ExpertFirst serves the Expert page at the page's address, as
	// web.first_page = "expert" asks, and the Simple page otherwise. Each
	// page has its own address too, simple and expert, whatever it says.
	ExpertFirst bool
	// Gen offers the Gen view of a run with an operator, as the flag
	// features.gen says in the process that serves the page. Off, the
	// selector has no Gen entry, and simple?view=gen sends the page to
	// the Simple page, even for a run that recorded reports.
	Gen bool
	// GenBatch is how long the Gen view collects the live steps' activity, the
	// setting gen.batch_seconds, before it sends it; zero is
	// defaultGenBatch.
	GenBatch time.Duration
	// GenQuietOK and GenRedraw are the settings gen.quiet_ok_minutes and
	// gen.redraw_every_minutes, which the Gen view's stall rows and its
	// Why this view read; zero for their defaults.
	GenQuietOK, GenRedraw time.Duration
	// Themes reads and saves the look the pages show, which their Theme
	// dialog picks.
	Themes Themes
}

// Web is the front end. Its zero value is not usable: make one with New.
type Web struct {
	token string
	hosts []string
	// ready is called once the page is up, with its address.
	ready func(url string)
	url   string
	// flushWait bounds how long the end waits for the pages to get the last
	// event, reflectWait how long Linger waits for a page while none is
	// open, and tailEvery how often the logs are read.
	flushWait   time.Duration
	reflectWait time.Duration
	tailEvery   time.Duration
	// uploadTotal is the most bytes of files a question takes,
	// askhuman.MaxUploadTotal but in a test.
	uploadTotal int64

	// model applies the run's events, and hands what they changed to
	// Changed.
	model *attach.Adapter

	mu       sync.Mutex
	page     []byte
	looprail string
	// design is the run's design event, nil until it came.
	design *events.Design
	// kinds are the home's kind limits, and given the inputs the invocation
	// gave.
	kinds map[string]int
	given map[string]any
	// recorded is the folder the run started in as the record of the run
	// folder recordedIn names it.
	recorded, recordedIn string
	after                AfterEnd
	// reply appends a reply to the run's replies, and reader reads what
	// the events point to; both nil until Attached.
	reply    func([]byte) error
	reader   *content.Reader
	attached chan struct{}

	// The page's view, as the model last stood: built in Changed, read by
	// the snapshot and the posts.
	view     runState
	steps    map[string]*stepView
	order    []string
	requests []*request
	// uploads are the paths of the files a person sent for each open
	// agent's question, by its id, which its answer gives.
	uploads map[string][]string
	// uploadBytes are the bytes of the files in uploads, by the question's
	// id, and answering the id of the answer being sent to each question,
	// which takes no upload until the run refused that answer. reserved is
	// the room the uploads being stored for each question hold.
	uploadBytes map[string]int64
	answering   map[string]string
	reserved    map[string]inFlight
	limits      map[string]limitView
	work        opWorkView
	turns       []turnView
	// sent is what the pages were last sent, by what it is about, so a
	// change that leaves a message as it was sends nothing.
	sent map[string]string

	// live holds what the logs say each step does, trail the last lines of
	// every step and records the last records, which no event carries.
	live map[string]*liveStep
	// agents are what each agent step's log says, as the Gen view's agent
	// card reads it, by its name in the events, and decisions the questions
	// the run asked, by id, with their answers once they came.
	agents    map[string]*gen.Activity
	decisions map[string]*simple.Decision
	asked     []string
	// times are the times of each step's runs, as the model last stood,
	// which its lines are shown by.
	times map[string]stepTimes
	trail []trailLine
	// outputLogs are the output.log each step, or item, names now, by
	// outputKey.
	outputLogs map[string]string
	// states are the view of each run's state, by its key, in stateOrder,
	// and startStates every start-state.json a step event named.
	states      map[string]*stateView
	stateOrder  []string
	startStates map[string]bool
	// loops are the loops of the looprail steps the model's steps are of,
	// by which a record of an earlier loop goes to its step there.
	loops   map[string]int
	records ring
	tail    *tailer

	clients map[*client]bool
	// pages counts the pages that followed the run before it ended and
	// did not get its end yet.
	pages    sync.WaitGroup
	finished chan struct{}
	// closing is closed by Close, which ends the events of every page.
	closing chan struct{}
	// watching counts the pages following the events, before and after the
	// run ended.
	watching int
	// over says the page ended: the run's end or Left. exit and verdict are
	// what it shows, and resume overrides the run's own command.
	over    bool
	exit    *int
	verdict string
	resume  string
	// titled is the title in force once this process set one on a run
	// that ended, which no event brings.
	titled *string
	// waiters wait for the outcome of a reply a post appended.
	waiters []*waiter
	// reflecting is closed when the running reflection returns, nil while
	// none runs, and asking counts the questions this process puts to the
	// operator of a run that ended. lingered is set once Linger stopped
	// keeping the server up. stirred is closed, and made again, whenever
	// watching, reflecting or asking changes, so Linger looks again. held
	// counts the times Linger found something keeping the server up, and so
	// waits for a stir with no grace period.
	reflecting chan struct{}
	asking     int
	lingered   bool
	held       int
	stirred    chan struct{}

	// expertFirst says the page's address serves the Expert page and
	// updateURL is the newer release. waits is what the page saw happen that
	// no event times, and redrawn is closed, and made again, whenever the run's view
	// changed, so each simple page draws it again.
	expertFirst bool
	updateURL   string
	// gen offers the Gen view, as Page.Gen says, and genBatch is its
	// batch window. active is closed, and made again, whenever a step
	// writes a line, which only the Gen view draws as it goes.
	gen                 bool
	genBatch            time.Duration
	genQuiet, genRedraw time.Duration
	active              chan struct{}
	// themes reads and saves the pages' look.
	themes  Themes
	waits   *simple.Waits
	redrawn chan struct{}
}

// New makes the front end for a server listening on addr, a loopback
// host:port, whose pages live under /token/. ready, when not nil, is called
// with the page's address once the page is drawn.
func New(addr, token string, ready func(url string)) *Web {
	w := &Web{
		token: token, ready: ready, url: PageURL(addr, token), flushWait: 5 * time.Second,
		hosts: allowedHosts(addr), steps: map[string]*stepView{}, clients: map[*client]bool{}, sent: map[string]string{},
		live: map[string]*liveStep{}, agents: map[string]*gen.Activity{}, decisions: map[string]*simple.Decision{}, times: map[string]stepTimes{}, outputLogs: map[string]string{}, uploads: map[string][]string{},
		uploadBytes: map[string]int64{}, answering: map[string]string{}, reserved: map[string]inFlight{}, uploadTotal: askhuman.MaxUploadTotal,
		states: map[string]*stateView{}, startStates: map[string]bool{}, finished: make(chan struct{}), reflectWait: reflectWait, tailEvery: tailEvery,
		closing: make(chan struct{}), stirred: make(chan struct{}), attached: make(chan struct{}),
		waits: simple.NewWaits(time.Now()), redrawn: make(chan struct{}), active: make(chan struct{}),
	}
	w.model = attach.Adapt(w)
	w.view.run = runView{State: events.RunRunning}
	return w
}

// PageURL is the address of the page a server listening on addr serves
// under token.
func PageURL(addr, token string) string { return "http://" + addr + "/" + token + "/" }

// URL is the page's address.
func (w *Web) URL() string { return w.url }

// Begin draws the page, keeps what p shows beyond the run's events, and
// calls ready.
func (w *Web) Begin(p Page) error {
	page, err := render.LiveServed(p.UpdateURL)
	if err != nil {
		return err
	}
	w.mu.Lock()
	w.page, w.kinds, w.given = page, p.Kinds, p.Given
	w.expertFirst, w.updateURL, w.themes = p.ExpertFirst, p.UpdateURL, p.Themes
	w.gen, w.genBatch = p.Gen, cmp.Or(p.GenBatch, defaultGenBatch)
	w.genQuiet, w.genRedraw = p.GenQuietOK, p.GenRedraw
	w.refreshRun()
	w.mu.Unlock()
	if w.ready != nil {
		w.ready(w.url)
	}
	return nil
}

// SetAfterEnd gives the page what it asks the operator with once the run
// ended.
func (w *Web) SetAfterEnd(a AfterEnd) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.after = a
	w.refreshRun()
}

// Mode names the page in the replies it appends. It makes Web an
// attach.Front, and an attach.Viewer.
func (w *Web) Mode() string { return Mode }

// Attached takes the function that appends a reply and the reader of what
// the events point to, and starts following the logs. It makes Web an
// attach.Front.
func (w *Web) Attached(reply func([]byte) error, reader *content.Reader) {
	w.mu.Lock()
	w.reply, w.reader = reply, reader
	w.tail = newTailer(w, reader)
	w.mu.Unlock()
	close(w.attached)
	go w.tail.run(w.finished, w.tailEvery)
}

// Event applies one event of the run to the model, and hands the line to
// the posts that wait for an outcome. It makes Web an attach.Front.
func (w *Web) Event(raw []byte, line events.Line, err error) {
	// A waiter hears the line before the model applies it, so the closed
	// event of an answer's question reaches it while the question is open.
	if err == nil && line.Direction == events.DirEvent {
		w.mu.Lock()
		w.wake(&line)
		w.mu.Unlock()
	}
	w.model.Event(raw, line, err)
}

// Reply appends reply to the run's replies, once Attach began.
func (w *Web) Reply(reply []byte) error {
	<-w.attached
	w.mu.Lock()
	send := w.reply
	w.mu.Unlock()
	return send(reply)
}

// Sync reads at once what the logs and the operator's turns hold that the
// page did not hear yet, as the end does, so a page drawn after it holds
// all of a run that ended.
func (w *Web) Sync() { w.sync(false) }

// sync is Sync, which with final hears the records held back too.
func (w *Web) sync(final bool) {
	w.mu.Lock()
	t := w.tail
	w.mu.Unlock()
	if t != nil {
		t.poll(final)
	}
}

// Exit is the exit code of the run's end, when its done event came.
func (w *Web) Exit() (int, bool) {
	var exit *int
	w.model.Read(func(run *model.Run) { exit = run.Exit })
	if exit == nil {
		return 0, false
	}
	return *exit, true
}

// Outputs are the looprail's outputs, by name, once the done event came.
func (w *Web) Outputs() map[string]any {
	w.mu.Lock()
	defer w.mu.Unlock()
	return maps.Clone(w.view.run.Outputs)
}

// Resume is how to continue the run, when it stopped with its checkpoint
// kept.
func (w *Web) Resume() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.view.run.Resume
}

// Stopped tells the page how to continue the run, when the run itself did
// not, as one whose runner died.
func (w *Web) Stopped(resume string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.resume = resume
	w.refreshRun()
}

// Done sends the pages the run's end, and waits until each page that is
// connected got it, or flushWait passed. The pages stay connected until
// they leave or Close ends them.
func (w *Web) Done(exit int) {
	w.end(&exit, "")
}

// Left ends the pages without the run's end, saying why: the page stopped
// following a run that goes on, or whose process died.
func (w *Web) Left(why string) {
	w.end(nil, why)
}

func (w *Web) end(exit *int, why string) {
	w.sync(true)
	w.mu.Lock()
	if w.over {
		w.mu.Unlock()
		return
	}
	w.over, w.exit, w.verdict = true, exit, why
	w.requests = nil
	w.refreshRun()
	w.wake(nil)
	close(w.finished)
	w.mu.Unlock()
	flushed := make(chan struct{})
	go func() {
		w.pages.Wait()
		close(flushed)
	}()
	select {
	case <-flushed:
	case <-time.After(w.flushWait):
	}
}

// Close ends the events of every page, so each says looprail stopped
// serving it. The server calls it before it shuts down: once the run
// ended, no page's events end on their own.
func (w *Web) Close() {
	w.mu.Lock()
	defer w.mu.Unlock()
	select {
	case <-w.closing:
	default:
		close(w.closing)
	}
}

// stir wakes Linger to look again at what keeps the server up. w.mu must
// be held.
func (w *Web) stir() {
	close(w.stirred)
	w.stirred = make(chan struct{})
}

// verdict says why a run that exited with exit ended as end.
func verdict(exit int, end string) string {
	switch end {
	case events.EndPassed:
		return "every step passed or was skipped"
	case events.EndCancelled:
		return "a signal or its client stopped it"
	case events.EndInterrupted:
		return "its server went away"
	}
	switch exit {
	case 1:
		return "a step failed"
	case 2:
		return "the run could not start"
	}
	return "the run stopped"
}

// waiter is a post waiting for the outcome of its reply. check is called
// with each event line, and with nil after a change of the model and once
// the page ended; it says whether the outcome came. w.mu is held.
type waiter struct {
	check func(line *events.Line) bool
	done  chan struct{}
	// ended says the page ended before the outcome came.
	ended bool
}

// wake hands line to each waiter, and drops those whose outcome came. w.mu
// must be held.
func (w *Web) wake(line *events.Line) {
	kept := w.waiters[:0]
	for _, wt := range w.waiters {
		if w.over {
			wt.ended = true
		}
		if wt.ended || wt.check(line) {
			close(wt.done)
			continue
		}
		kept = append(kept, wt)
	}
	clear(w.waiters[len(kept):])
	w.waiters = kept
}

// await appends reply, a reply the post built with the id id, and waits
// until check says its outcome came, ctx ends, or limit passes when it is
// not zero. check is called as a waiter's is, under w.mu. It gives the
// error appending the reply gave, and errNoOutcome when nothing came.
func (w *Web) await(ctx context.Context, reply any, limit time.Duration, check func(line *events.Line) bool) error {
	b, err := json.Marshal(reply)
	if err != nil {
		return err
	}
	wt := &waiter{check: check, done: make(chan struct{})}
	w.mu.Lock()
	if w.over {
		w.mu.Unlock()
		return errNotWaiting
	}
	w.waiters = append(w.waiters, wt)
	w.mu.Unlock()
	if err := w.Reply(b); err != nil {
		w.forget(wt)
		return err
	}
	var timeout <-chan time.Time
	if limit > 0 {
		t := time.NewTimer(limit)
		defer t.Stop()
		timeout = t.C
	}
	select {
	case <-wt.done:
		if wt.ended {
			return errNotWaiting
		}
		return nil
	case <-ctx.Done():
		w.forget(wt)
		return ctx.Err()
	case <-timeout:
		w.forget(wt)
		return errNoOutcome
	}
}

func (w *Web) forget(wt *waiter) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for i, o := range w.waiters {
		if o == wt {
			w.waiters = append(w.waiters[:i], w.waiters[i+1:]...)
			return
		}
	}
}

var (
	errNotWaiting = errors.New("the run is not waiting for that: it was answered already, or the run moved on")
	errNoOutcome  = errors.New("the run has not taken it yet")
)
