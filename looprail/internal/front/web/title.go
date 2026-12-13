package web

import (
	"context"
	"errors"
	"net/http"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/attach"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

var (
	errNoTitle   = errors.New(`a title is posted as {"reply": "title", "title": "..."}, with an empty title to clear it`)
	errNoRetitle = errors.New("this page cannot set the run's title: no runner runs the run, and the page cannot write its folder")
)

// titleReply sets the title a person posts as {"reply": "title",
// "title": "..."}, or clears it with an empty one: through the runner while
// the run goes, in this process once it ended, as an ask is.
func (w *Web) titleReply(rw http.ResponseWriter, r *http.Request, title *string) {
	if title == nil {
		respond(rw, http.StatusBadRequest, reply{Error: errNoTitle.Error()})
		return
	}
	if err := w.retitle(r.Context(), *title); err != nil {
		code := http.StatusConflict
		if errors.Is(err, context.Canceled) {
			code = http.StatusServiceUnavailable
		}
		respond(rw, code, reply{Error: err.Error()})
		return
	}
	respond(rw, http.StatusOK, reply{OK: true})
}

// retitle hands title to the runner as a title reply while the run goes,
// and once it ended has the command line write it to the run folder, and
// shows the title in force it gives.
func (w *Web) retitle(ctx context.Context, title string) error {
	w.awaitEnd(ctx)
	w.mu.Lock()
	live := !w.over && w.view.state != events.RunDone
	after, reader := w.after.Title, w.reader
	ended := w.over && after != nil && reader != nil
	w.mu.Unlock()
	switch {
	case live:
		return w.titleRunner(ctx, title)
	case !ended:
		return errNoRetitle
	}
	shown, err := after(ctx, reader.Dir(), title)
	if err != nil {
		return err
	}
	w.mu.Lock()
	w.titled = &shown
	w.refreshRun()
	w.mu.Unlock()
	return nil
}

// titleRunner appends a title reply and waits for the run event it sends,
// or its refusal. A title the run already shows sends no run event, so no
// outcome within outcomeWait is taken as done.
func (w *Web) titleRunner(ctx context.Context, title string) error {
	id := attach.NewID()
	var refused error
	err := w.await(ctx, events.TitleReply{ReplyMeta: events.ReplyMeta{ID: id}, Title: title}, outcomeWait, func(line *events.Line) bool {
		if line == nil {
			return false
		}
		switch e := line.Value.(type) {
		case *events.Error:
			if e.Reply == id {
				refused = refusalOf(e)
				return true
			}
		case *events.Run:
			return true
		}
		return false
	})
	switch {
	case errors.Is(err, errNoOutcome):
		return nil
	case err != nil:
		return err
	}
	return refused
}

// mayRetitle says the page may set the run's title: through the runner
// while the run goes, or in this process once it ended. w.mu must be held.
func (w *Web) mayRetitle() bool {
	return !w.over && w.view.state != events.RunDone || w.over && w.after.Title != nil && w.reader != nil
}
