package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/browser"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/term"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/web"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/flow"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator/oprun"
	"github.com/SkyG-Org/Looprail/looprail/internal/runner"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/migrate"
	"github.com/SkyG-Org/Looprail/looprail/internal/update"
)

// webStatusFlag is the flag of status that follows a run as run --web
// showed it, and web2StatusFlag as run --web2 did.
const (
	webStatusFlag  = "--web"
	web2StatusFlag = "--web2"
)

// webHooks lets tests open the page without a browser and learn its
// address, and see what the front end of status and run gets.
type webHooks struct {
	open    func(url string) error
	serving func(url string)
	front   frontWrap
	// listen, when set, opens the page's listener in place of net.Listen:
	// tests use it to hand over a listener they already hold, so no other
	// process can take the port between a probe and the run's listen.
	listen func(network, addr string) (net.Listener, error)
}

// webAddr is the address --addr names: a port alone, or :port, is on
// 127.0.0.1, and any host must be a loopback one.
func webAddr(addr string) (string, error) {
	switch {
	case addr == "":
		return "127.0.0.1:0", nil
	case strings.Trim(addr, "0123456789") == "":
		addr = "127.0.0.1:" + addr
	case strings.HasPrefix(addr, ":"):
		addr = "127.0.0.1" + addr
	}
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return "", fmt.Errorf("--addr %s: %w", addr, err)
	}
	if !web.Loopback(host) {
		return "", fmt.Errorf("--addr %s is not a loopback address: the page answers what the run asks, so it serves this machine only", addr)
	}
	return addr, nil
}

// runWeb is run --web, and run --web2, whose page is the simple one. The
// run goes in a runner, as run --std's does, and this process serves the
// page and attaches to it: the page shows the run's events and hands each
// answer and control to the runner as a reply. A signal is passed on to the runner; with a terminal on stdin
// and stderr, a person is there, and Ctrl-C asks whether the run keeps
// going instead.
func runWeb(ctx context.Context, opts runOptions, stdin io.Reader, stderr io.Writer, h webHooks) int {
	if _, err := webAddr(opts.addr); err != nil {
		fmt.Fprintf(stderr, "looprail: %v\n", err)
		return 2
	}
	if opts.loaded == nil {
		data, src, err := runner.ReadLooprail(opts.path, stdin)
		opts.loaded = &runner.Loaded{Data: data, Src: src, Err: err}
	}
	opts.confirm = opts.confirms()
	opts.offer = opts.migrates() && promptTerminals(stdin, stderr)
	update.Start()
	page, pageErr := webPage(opts)
	if pageErr != nil && (opts.offer || opts.migrate) && opensForUpdate(opts) {
		// The page opens before the file loads, to show the runner's offer
		// to update it, or with --migrate the run the runner starts once it
		// has updated it.
		page, pageErr = flagPage(opts), nil
	}
	page.UpdateURL = updateURL()
	if pageErr != nil {
		// The runner reads the same looprail, and says what is wrong with it.
		p, err := startRunner(opts, stdin, stderr)
		if err != nil {
			fmt.Fprintf(stderr, "looprail: %v\n", err)
			return 2
		}
		code := p.Wait()
		p.Remove()
		return max(code, 2)
	}
	// The page listens before the runner starts, so the runner's notifier
	// knows the page a click opens.
	ln, token, err := listenWeb(opts.addr, h)
	if err != nil {
		fmt.Fprintf(stderr, "looprail: %v\n", err)
		return 2
	}
	if opts.notify.On() {
		opts.notify.WebURL = web.PageURL(ln.Addr().String(), token)
	}
	p, err := startRunner(opts, stdin, stderr)
	if err != nil {
		ln.Close()
		fmt.Fprintf(stderr, "looprail: %v\n", err)
		return 2
	}
	flag, command := webStatusFlag, followRunWeb
	if opts.web2 {
		flag, command = web2StatusFlag, followRunWeb2
	}
	var resume string
	code := serveOn(ctx, ln, token, "follow the run and answer it", stderr, h, func(w *web.Web) int {
		if err := w.Begin(page); err != nil {
			fmt.Fprintf(stderr, "looprail: %v\n", err)
			p.Signal(os.Interrupt)
			p.Wait()
			p.Remove()
			return 2
		}
		w.SetAfterEnd(afterEnd)
		var leave func() bool
		if _, tty, ok := terminals(stdin, stderr); ok {
			lines := newTypedLines(stdin)
			leave = func() bool {
				answers, stop := lines.ask()
				defer stop()
				return leaving{dir: p.Dir, runDir: func() string { return movedTo(p.Dir) }, flag: flag,
					reply: w.Reply, ended: p.Done(), answers: answers, out: tty}.leave()
			}
		}
		kept := make(chan struct{})
		stopForwarding := forwardSignals(ctx, p, leave, kept)
		attached := make(chan struct{})
		go func() {
			defer close(attached)
			if err := attachFront(context.Background(), command, p.Dir, w, h.front); err != nil {
				fmt.Fprintf(stderr, "looprail: reading the run's events: %v\n", err)
			}
		}()
		select {
		case <-kept:
			stopForwarding()
			w.Left("looprail stopped following the run; the run goes on")
			return 0
		case <-attached:
		}
		code := p.Wait()
		stopForwarding()
		p.Remove()
		resume = w.Resume()
		printOutputs(stderr, w.Outputs())
		return code
	})
	if resume != "" {
		fmt.Fprintf(stderr, "looprail: stopped; to continue, run:\n  %s\n", resume)
	}
	return code
}

// webPage is what run --web's page shows beyond the run's events: the
// home's kind limits and the inputs given; the page takes the folder the
// run started in from the run's record. The looprail is loaded as the
// runner loads it only to say what is wrong with it before a page opens;
// the page draws the looprail from the run's design event.
func webPage(opts runOptions) (web.Page, error) {
	l := opts.loaded
	if l.Err != nil {
		return web.Page{}, l.Err
	}
	f, err := spec.Parse(l.Data, l.Src)
	if err != nil {
		return web.Page{}, err
	}
	if err := f.LoadRuns("."); err != nil {
		return web.Page{}, err
	}
	if err := f.ApplySets(opts.sets); err != nil {
		return web.Page{}, err
	}
	page := flagPage(opts)
	if opts.web2 {
		page.Caps = caps(f, "", map[string]int{})
	}
	return page, nil
}

// caps are the max_loops of the gates of f and of the looprails it runs, by
// their name in the design event, as review/check, which the simple page
// shows beside a gate's send-backs: the design event does not carry them.
func caps(f *spec.File, prefix string, out map[string]int) map[string]int {
	for _, s := range f.Steps {
		if s.MaxLoops != nil {
			out[prefix+s.Name] = int(*s.MaxLoops)
		}
		if s.Child != nil {
			caps(s.Child, prefix+s.Name+"/", out)
		}
	}
	return out
}

// flagPage is what webPage shows, made from the flags alone.
func flagPage(opts runOptions) web.Page {
	page := web.Page{Simple: opts.web2}
	if ks := runner.KindSlots(opts.kinds); ks != nil {
		page.Kinds = ks.Limits
	}
	if opts.inputs != "" {
		dec := json.NewDecoder(strings.NewReader(opts.inputs))
		dec.UseNumber()
		dec.Decode(&page.Given)
	}
	return page
}

// olderMajor says whether the looprail file at path, or a looprail it runs,
// is of an older spec major the runner can offer to update: one it plans to
// rewrite. A looprail on stdin never is.
func olderMajor(path string) bool {
	return olderPlan(path) != nil
}

// olderPlan is the plan that updates the looprail file at path, and the
// looprails it runs, when olderMajor says so, and nil otherwise.
func olderPlan(path string) *migrate.Result {
	if runner.FromStdin(path) {
		return nil
	}
	return planAll([]string{path})
}

// opensForUpdate says whether run --web opens its page on a looprail that
// does not load, for the runner to update it first: when it, or a looprail
// it runs, is of an older major. With --migrate, a step left by hand keeps
// the run from starting, so the page does not open, and the runner says
// which places to change.
func opensForUpdate(opts runOptions) bool {
	r := olderPlan(opts.path)
	if r == nil {
		return false
	}
	ev := migrateEvent(r)
	return !opts.migrate || !ev.ByHand()
}

// afterEnd is what the page asks the operator of a run that ended with:
// the operator opened on the run folder in this process, as looprail ask
// and looprail reflect open it; and how it writes a person's title there.
var afterEnd = web.AfterEnd{
	Ask: func(ctx context.Context, dir, question string) (string, string, error) {
		return oprun.AskRun(ctx, dir, question, nil)
	},
	Reflect: func(ctx context.Context, dir string) (string, string, error) {
		return oprun.ReflectRun(ctx, dir, nil)
	},
	Title: func(_ context.Context, dir, title string) (string, error) {
		return flow.TitleEnded(dir, title)
	},
}

// typedLines reads the lines a person types on stdin, and hands each to the
// question of leaving while it waits for one.
type typedLines struct {
	mu    sync.Mutex
	asked chan string
	ended bool
}

func newTypedLines(stdin io.Reader) *typedLines {
	t := &typedLines{}
	go func() {
		sc := bufio.NewScanner(stdin)
		for sc.Scan() {
			t.mu.Lock()
			if t.asked != nil {
				t.asked <- sc.Text()
				t.asked = nil
			}
			t.mu.Unlock()
		}
		t.mu.Lock()
		t.ended = true
		if t.asked != nil {
			close(t.asked)
			t.asked = nil
		}
		t.mu.Unlock()
	}()
	return t
}

// ask hands the next line typed to the channel it returns, until stop is
// called. The channel is closed once stdin ended.
func (t *typedLines) ask() (<-chan string, func()) {
	t.mu.Lock()
	defer t.mu.Unlock()
	ch := make(chan string, 1)
	if t.ended {
		close(ch)
		return ch, func() {}
	}
	t.asked = ch
	return ch, func() {
		t.mu.Lock()
		defer t.mu.Unlock()
		if t.asked == ch {
			t.asked = nil
		}
	}
}

// serveWeb serves the page, on addr while follow feeds it, and ends the
// page with the exit code follow returns. A page that offers to ask the
// operator or have it reflect stays up while a page is open, or a question
// or a reflection runs, and for a grace period after, until ctx ends. what
// says what the page is for.
func serveWeb(ctx context.Context, addr, what string, stderr io.Writer, h webHooks, follow func(*web.Web) int) int {
	ln, token, err := listenWeb(addr, h)
	if err != nil {
		fmt.Fprintf(stderr, "looprail: %v\n", err)
		return 2
	}
	return serveOn(ctx, ln, token, what, stderr, h, follow)
}

// listenWeb opens the page's listener on addr and makes the page's token.
func listenWeb(addr string, h webHooks) (net.Listener, string, error) {
	addr, err := webAddr(addr)
	if err != nil {
		return nil, "", err
	}
	listen := h.listen
	if listen == nil {
		listen = net.Listen
	}
	ln, err := listen("tcp", addr)
	if err != nil {
		return nil, "", err
	}
	token, err := web.Token()
	if err != nil {
		ln.Close()
		return nil, "", err
	}
	return ln, token, nil
}

// serveOn is serveWeb on a listener already open, whose pages live under
// token.
func serveOn(ctx context.Context, ln net.Listener, token, what string, stderr io.Writer, h webHooks, follow func(*web.Web) int) int {
	open := h.open
	if open == nil {
		open = browser.Open
	}
	// opened is made once the page is up, and closed once the opener
	// returns: $BROWSER may not return until the browser quits.
	var opened chan struct{}
	w := web.New(ln.Addr().String(), token, func(url string) {
		opened = make(chan struct{})
		fmt.Fprintf(stderr, "looprail: following the run at %s\n", url)
		if h.serving != nil {
			h.serving(url)
		}
		go func(opened chan struct{}) {
			defer close(opened)
			if err := open(url); err != nil {
				fmt.Fprintf(stderr, "looprail: could not open a browser: %v\nlooprail: open %s to %s\n", err, url, what)
			}
		}(opened)
	})
	srv := &http.Server{Handler: w.Handler(), ReadHeaderTimeout: 10 * time.Second}
	go srv.Serve(ln)
	code := follow(w)
	w.Done(code)
	if w.Offers() {
		fmt.Fprintf(stderr, "looprail: the run is over; the page stays up while it is open, to Self-reflect or ask the operator; press Ctrl-C to end now\n")
	}
	w.Linger(ctx)
	w.Close()
	shutdown, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if srv.Shutdown(shutdown) != nil {
		srv.Close()
	}
	if opened != nil {
		select {
		case <-opened:
		case <-time.After(time.Second):
		}
	}
	return code
}

// printOutputs writes the run's outputs to stderr as the run ends, as the
// end of run --tui does, so they outlive the page. It writes nothing when
// there are none.
func printOutputs(stderr io.Writer, outputs map[string]any) {
	if lines := term.Outputs(outputs, useColor(stderr)); len(lines) > 0 {
		fmt.Fprintf(stderr, "\n%s\n", strings.Join(lines, "\n"))
	}
}
