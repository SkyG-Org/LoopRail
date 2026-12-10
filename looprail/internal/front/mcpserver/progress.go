package mcpserver

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/supervisor"
)

// wait is Supervisor.StatusUntil with wait. While it waits, a request that
// carries a progress token gets a progress notification on each change of
// the supervisor and every ProgressEvery, and one more with the answer's
// status; none is sent after it returns.
func (h *handlers) wait(ctx context.Context, req *mcp.CallToolRequest, id string, wait time.Duration, until supervisor.WaitFor) ([]supervisor.Status, error) {
	sup := h.o.Supervisor
	token := progressToken(req)
	if token == nil || wait <= 0 {
		return sup.StatusUntil(ctx, id, wait, until)
	}
	p := &progress{ss: req.Session, token: token}
	wctx, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		h.reportProgress(wctx, p, id)
	}()
	all, err := sup.StatusUntil(ctx, id, wait, until)
	stop()
	<-done
	if err == nil {
		p.send(ctx, all)
	}
	return all, err
}

func progressToken(req *mcp.CallToolRequest) any {
	if req == nil || req.Params == nil || req.Session == nil {
		return nil
	}
	return req.Params.GetProgressToken()
}

func (h *handlers) reportProgress(ctx context.Context, p *progress, id string) {
	sup := h.o.Supervisor
	tick := time.NewTicker(cmp.Or(h.o.ProgressEvery, progressEvery))
	defer tick.Stop()
	_, seq, wake := sup.Changes(0)
	for {
		if all, err := sup.Status(ctx, id, 0); err == nil {
			p.send(ctx, all)
		}
		select {
		case <-wake:
			_, seq, wake = sup.Changes(seq)
		case <-tick.C:
		case <-ctx.Done():
			return
		}
	}
}

// progress is one call's notifications. MCP wants Progress to grow with
// every notification, but the finished-step count stays put while a step
// runs, so each repeat moves part of the way to the next whole step.
type progress struct {
	ss      *mcp.ServerSession
	token   any
	sent    bool
	base    int
	repeats int
}

func (p *progress) next(done int) float64 {
	if !p.sent || done > p.base {
		p.sent, p.base, p.repeats = true, done, 0
		return float64(done)
	}
	p.repeats++
	return float64(p.base) + 1 - 1/float64(p.repeats+1)
}

func (p *progress) send(ctx context.Context, all []supervisor.Status) {
	if ctx.Err() != nil {
		return
	}
	done, total, msg := progressOf(all, time.Now())
	p.ss.NotifyProgress(ctx, &mcp.ProgressNotificationParams{ProgressToken: p.token, Progress: p.next(done), Total: float64(total), Message: msg})
}

// waitFacts says in short what the wait w met so far at now: its attempt
// past the first, the time left of its timeout or its retry_delay, the
// last status and unanswered requests of an api wait, and whether a
// signal wait takes a signal. It is "" for a wait that met nothing yet.
func waitFacts(w supervisor.Wait, now time.Time) string {
	var f []string
	if w.Attempts > 1 {
		f = append(f, fmt.Sprintf("attempt %d of %d", w.Attempt, w.Attempts))
	}
	switch {
	case w.RetryAt != nil:
		f = append(f, "next attempt in "+engine.Elapsed(&now, w.RetryAt, now))
	case w.TimeoutAt != nil:
		f = append(f, engine.Elapsed(&now, w.TimeoutAt, now)+" of its timeout left")
	}
	if a := w.API; a != nil {
		if a.Status != 0 {
			f = append(f, fmt.Sprintf("last status %d", a.Status))
		}
		if a.Unanswered > 0 {
			f = append(f, fmt.Sprintf("%d of %d unanswered in a row", a.Unanswered, a.MaxUnanswered))
		}
	}
	if w.TakesSignal {
		f = append(f, "takes a signal")
	}
	return strings.Join(f, ", ")
}

// progressOf counts the finished steps and the steps of the runs, and says
// which steps run, with their model and elapsed time, or each run's state
// when none does. A wait step that waits on its condition says what for,
// and since how long, as it is not at work.
func progressOf(all []supervisor.Status, now time.Time) (done, total int, msg string) {
	var parts []string
	for _, st := range all {
		var running []string
		for _, s := range st.Steps {
			total++
			w := slices.IndexFunc(st.Waiting, func(w supervisor.Wait) bool { return w.Step == s.Name })
			switch {
			case s.Status == "passed" || s.Status == "skipped":
				done++
			case s.Status == "running" && w >= 0:
				r := s.Name + " waiting for: " + st.Waiting[w].Description
				if since := st.Waiting[w].Since; since != nil {
					r += " " + engine.Elapsed(since, nil, now)
				}
				if f := waitFacts(st.Waiting[w], now); f != "" {
					r += " (" + f + ")"
				}
				running = append(running, r)
			case s.Status == "running":
				r := s.Name + " running"
				if s.Model != "" {
					r += " (" + s.Model + ")"
				}
				if s.Started != nil {
					r += " " + engine.Elapsed(s.Started, nil, now)
				}
				running = append(running, r)
			}
		}
		part := string(st.State)
		if len(running) > 0 {
			part = strings.Join(running, ", ")
		}
		if st.Changes != nil {
			part += " · " + st.Changes.String()
		}
		if len(all) > 1 {
			part = fmt.Sprintf("%s: %s", st.ID, part)
		}
		parts = append(parts, part)
	}
	return done, total, strings.Join(parts, "; ")
}
