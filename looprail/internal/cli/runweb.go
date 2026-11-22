package cli

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/SkyG-Org/LoopRail/looprail/internal/front/render"
	"github.com/SkyG-Org/LoopRail/looprail/internal/front/web"
	"github.com/SkyG-Org/LoopRail/looprail/internal/run/rundir"
)

// webHooks lets tests open the page without a browser and learn its
// address.
type webHooks struct {
	open    func(url string) error
	serving func(url string)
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

func runWeb(ctx context.Context, opts runOptions, stdin io.Reader, stderr io.Writer, h webHooks) int {
	var ran runFolder
	var stopped bool
	design := render.Classic
	if opts.web2 {
		design = render.V2
	}
	code := serveWeb(ctx, design, opts.addr, "follow the run and answer it", stderr, h, func(w *web.Web) int {
		code, _ := runLooprail(ctx, opts, stdin, w, stderr, stderr, &ran)
		stopped = (ctx.Err() != nil || ran.killed) && ran.dir != "" && rundir.HasCheckpoint(ran.dir)
		if stopped {
			w.Stopped(resumeCommand(ran))
		}
		return code
	})
	if stopped {
		fmt.Fprintf(stderr, "looprail: stopped; to continue, run:\n  %s\n", resumeCommand(ran))
	}
	return code
}

// serveWeb serves the page, drawn in design, on addr while follow feeds it,
// and ends the page with the exit code follow returns. A page that offers a
// Self-reflect stays up while one is asked for or runs, until ctx ends.
// what says what the page is for.
func serveWeb(ctx context.Context, design render.Design, addr, what string, stderr io.Writer, h webHooks, follow func(*web.Web) int) int {
	addr, err := webAddr(addr)
	if err != nil {
		fmt.Fprintf(stderr, "looprail: %v\n", err)
		return 2
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		fmt.Fprintf(stderr, "looprail: %v\n", err)
		return 2
	}
	token, err := web.Token()
	if err != nil {
		ln.Close()
		fmt.Fprintf(stderr, "looprail: %v\n", err)
		return 2
	}
	open := h.open
	if open == nil {
		open = openBrowser
	}
	// opened is made once the page is up, and closed once the opener
	// returns: $BROWSER may not return until the browser quits.
	var opened chan struct{}
	w := web.New(design, ln.Addr().String(), token, func(url string) {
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
		fmt.Fprintf(stderr, "looprail: the run is over; the page offers a Self-reflect for a while, press Ctrl-C to end now\n")
	}
	w.Linger(ctx)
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
