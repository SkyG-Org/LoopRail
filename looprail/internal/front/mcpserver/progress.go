package mcpserver

import (
	"cmp"
	"context"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/web/simple"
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
// what the status bar of each says, its run's id first when there are
// more than one.
func progressOf(all []runView, now time.Time) (done, total int, msg string) {
	var parts []string
	for _, rv := range all {
		for _, s := range rv.m.Steps {
			total++
			if s.Status == model.Passed || s.Status == model.Skipped {
				done++
			}
		}
		part := statusText(rv, now)
		if len(all) > 1 {
			part = rv.facts.ID + ": " + part
		}
		parts = append(parts, part)
	}
	return done, total, strings.Join(parts, "; ")
}

// statusText is what the status bar of the run rv says at now, as the
// Simple page draws it from front/progress and the waits the server saw:
// the step it is at and what it does, the wait steps waiting on their
// condition and the estimate. A run whose process is gone with no done
// event says why it stopped.
func statusText(rv runView, now time.Time) string {
	in := simple.Input{Run: rv.m, Now: now, Waits: rv.waits}
	if !live(rv.state) && rv.m.Exit == nil {
		in.Over, in.Exit, in.Left = true, rv.facts.Exit, taskMessage(rv, rv.state)
	}
	return simple.Build(in).Text()
}
