package mcpserver

import (
	"cmp"
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
)

// wait is tracker.statusUntil with wait. While it waits, a request that
// carries a progress token gets a progress notification on each change of
// the runs and every ProgressEvery, and one more with the answer's status;
// none is sent after it returns.
func (h *handlers) wait(ctx context.Context, req *mcp.CallToolRequest, id string, wait time.Duration, until WaitFor) ([]runView, error) {
	token := progressToken(req)
	if token == nil || wait <= 0 {
		return h.t.statusUntil(ctx, id, wait, until)
	}
	p := &progress{ss: req.Session, token: token}
	wctx, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		h.reportProgress(wctx, p, id)
	}()
	all, err := h.t.statusUntil(ctx, id, wait, until)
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
	tick := time.NewTicker(cmp.Or(h.o.ProgressEvery, progressEvery))
	defer tick.Stop()
	for {
		wake := h.t.wake()
		if all, err := h.t.get(id); err == nil {
			p.send(ctx, all)
		}
		select {
		case <-wake:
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

func (p *progress) send(ctx context.Context, all []runView) {
	if ctx.Err() != nil {
		return
	}
	done, total, msg := progressOf(all, time.Now())
	p.ss.NotifyProgress(ctx, &mcp.ProgressNotificationParams{ProgressToken: p.token, Progress: p.next(done), Total: float64(total), Message: msg})
}

// progressOf counts the finished steps and the steps of the runs, and says
// which steps run, with their model and elapsed time, or each run's state
// when none does. A wait step that waits on its condition says what for,
// since how long and what it met so far, as model.Wait.Facts says it for
// every front end, as it is not at work.
func progressOf(all []runView, now time.Time) (done, total int, msg string) {
	var parts []string
	for _, rv := range all {
		var running []string
		for _, s := range rv.m.Steps {
			total++
			w := rv.m.WaitOf(s.Name, nil)
			switch {
			case s.Status == model.Passed || s.Status == model.Skipped:
				done++
			case s.Status == model.Running && w != nil:
				r := s.Name + " waiting for: " + w.Description
				if w.Since != nil {
					r += " " + model.Elapsed(w.Since, nil, now)
				}
				if f := strings.Join(w.Facts(now), ", "); f != "" {
					r += " (" + f + ")"
				}
				running = append(running, r)
			case s.Status == model.Running:
				r := s.Name + " running"
				if s.Model != "" {
					r += " (" + s.Model + ")"
				}
				if s.Started != nil {
					r += " " + model.Elapsed(s.Started, nil, now)
				}
				running = append(running, r)
			}
		}
		part := rv.state
		if len(running) > 0 {
			part = strings.Join(running, ", ")
		}
		if c := rv.m.Changes; c != nil {
			part += " · " + model.ChangesText(c)
		}
		if len(all) > 1 {
			part = fmt.Sprintf("%s: %s", rv.facts.ID, part)
		}
		parts = append(parts, part)
	}
	return done, total, strings.Join(parts, "; ")
}
